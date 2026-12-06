package workbuddy

// Service owns the accounts, the rest/affinity bookkeeping, the local proxy
// and model registration. It is the Go counterpart of the plugin's core
// service: accounts answer one after another, failures rest an account for a
// while, and the catalogue is written back into the model list so WorkBuddy
// models can be selected like any other.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"veylo/internal/base/db"
)

const (
	checkinInterval = 5 * time.Minute
	checkinRetry    = 30 * time.Minute
	checkinSureHour = 12

	restRestricted = 2 * 60 * time.Minute
	restExhausted  = 30 * time.Minute
	restRateLimit  = time.Minute
	restRateMax    = 30 * time.Minute
	restUnknown    = time.Minute
	restUnknownMax = 10 * time.Minute
	restForget     = 30 * time.Minute
	restProbe      = time.Minute
	stickTTL       = 5 * time.Minute
	stickMax       = 512

	usedLow   = 90
	usedSpent = 98
)

// beijingZone is the product's reporting timezone (UTC+8, no DST).
func beijingZone() *time.Location { return time.FixedZone("CST", 8*3600) }

// Deps wires a service to its host.
type Deps struct {
	DB     *db.DB
	Logger *slog.Logger
	Now    func() int64
	// EmitChanged is called after any change the settings page should see.
	EmitChanged func()
	EmitLogin   func(LoginEvent)
	// RegisterModels writes the proxy's models into the model list; RemoveModels
	// takes them out again when the proxy is disabled. Both may be nil in tests.
	RegisterModels func(baseURL string, models []Model) error
	RemoveModels   func() error
}

// Service is the built-in WorkBuddy plugin's runtime.
type Service struct {
	deps   Deps
	repo   *repo
	client *client
	salt   string
	extras *extraStore
	log    *slog.Logger

	mu              sync.Mutex
	accounts        []Account
	enabled         bool
	auto            bool
	preferred       string
	registered      bool
	proxy           *Proxy
	providerState   string
	providerMessage string
	modelsCache     []Model

	sessions       map[string]*Session
	rateStrikes    map[string]strike
	unknownStrikes map[string]strike
	probeAt        map[string]int64
	sticks         map[string]stick
	logins         map[string]*loginAttempt

	syncMu    sync.Mutex
	checkinMu sync.Mutex
	started   bool
	stopCh    chan struct{}
	stopped   chan struct{}
}

type strike struct {
	n     int
	until int64
}

type stick struct {
	accountID string
	at        int64
}

type loginAttempt struct {
	accountID string
	cancelled bool
	cancel    context.CancelFunc
}

// New builds the service from persisted state.
func New(deps Deps) *Service {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.Now == nil {
		deps.Now = nowMillis
	}
	r := &repo{db: deps.DB}
	salt := randomHex(16)
	s := &Service{
		deps: deps, repo: r, client: newClient(), salt: salt, extras: newExtraStore(salt), log: deps.Logger,
		accounts:       r.accounts(),
		enabled:        r.setting(keyEnabled) != "0",
		auto:           r.setting(keyAuto) != "0",
		preferred:      r.setting(keyPreferred),
		registered:     r.setting(keyRegistered) == "1",
		sessions:       map[string]*Session{},
		rateStrikes:    map[string]strike{},
		unknownStrikes: map[string]strike{},
		probeAt:        map[string]int64{},
		sticks:         map[string]stick{},
		logins:         map[string]*loginAttempt{},
		stopCh:         make(chan struct{}),
		stopped:        make(chan struct{}),
	}
	if s.enabled {
		if s.registered {
			s.providerState = "registered"
		} else {
			s.providerState = "missing"
		}
	} else {
		s.providerState = "disabled"
	}
	return s
}

// Start launches the proxy and the check-in loop.
func (s *Service) Start() {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()
	go func() {
		if err := s.Sync(); err != nil {
			s.log.Warn("WorkBuddy proxy failed to start", "err", err)
		}
		s.autoCheckinAll()
	}()
	go func() {
		ticker := time.NewTicker(checkinInterval)
		defer ticker.Stop()
		defer close(s.stopped)
		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				s.autoCheckinAll()
			}
		}
	}()
}

// Stop closes the local server and the check-in loop.
func (s *Service) Stop() {
	s.mu.Lock()
	select {
	case <-s.stopCh:
		s.mu.Unlock()
		return
	default:
	}
	close(s.stopCh)
	s.mu.Unlock()
	if s.proxy != nil {
		s.proxy.Stop()
	}
}

func (s *Service) changed() {
	if s.deps.EmitChanged != nil {
		s.deps.EmitChanged()
	}
}

func (s *Service) now() int64 {
	return s.deps.Now()
}

// Snapshot is the page's view.
func (s *Service) Snapshot() Snapshot {
	s.mu.Lock()
	records := s.orderedLocked(s.now())
	preferred := ""
	for _, rec := range records {
		if rec.ID == s.preferred && rec.Status != "expired" {
			preferred = rec.ID
		}
	}
	accounts := make([]AccountView, 0, len(records))
	for _, rec := range records {
		accounts = append(accounts, s.accountViewLocked(rec, preferred))
	}
	view := ProxyView{
		Enabled: s.enabled, ProviderID: PluginID,
		ProviderState: s.providerState, ProviderMessage: s.providerMessage,
	}
	if s.proxy != nil {
		view.Running = true
		view.Port = s.proxy.Port
		view.Endpoint = fmt.Sprintf("http://127.0.0.1:%d/p/••••/v1", s.proxy.Port)
	}
	out := Snapshot{Accounts: accounts, Proxy: view, AutoCheckin: s.auto}
	s.mu.Unlock()
	return out
}

func (s *Service) accountViewLocked(rec Account, preferred string) AccountView {
	view := AccountView{
		ID: rec.ID, Label: rec.Label, UID: rec.UID,
		Kind: "browser", Status: rec.Status, Usage: rec.Usage,
		UsageAt: rec.UsageAt, Checkin: rec.Checkin,
		CreatedAt: rec.CreatedAt, RestUntil: rec.RestUntil,
	}
	if rec.AuthType == AuthAPI {
		view.Kind = "api_key"
	}
	if rec.Plan != "" {
		view.Plan = stringPtr(rec.Plan)
	} else if rec.Usage != nil && rec.Usage.Plan != nil {
		view.Plan = rec.Usage.Plan
	}
	view.Preferred = preferred != "" && rec.ID == preferred
	if rec.StatusMessage != "" {
		view.StatusMessage = stringPtr(rec.StatusMessage)
	}
	if rec.Checkin != nil {
		day := localDay(s.now())
		view.CheckedIn = rec.Checkin.Day == day &&
			(rec.Checkin.Outcome == CheckinClaimed || rec.Checkin.Outcome == CheckinDone)
	}
	if rec.RestUntil > s.now() && rec.RestReason != "" {
		view.RestReason = stringPtr(rec.RestReason)
	}
	return view
}

// ---- accounts -------------------------------------------------------------------

func (s *Service) orderedLocked(at int64) []Account {
	records := append([]Account(nil), s.accounts...)
	usable := make([]Account, 0, len(records))
	resting := make([]Account, 0)
	for _, rec := range records {
		if rec.RestUntil <= at {
			usable = append(usable, rec)
		} else {
			resting = append(resting, rec)
		}
	}
	active := make([]Account, 0, len(usable))
	expired := make([]Account, 0)
	for _, rec := range usable {
		if rec.Status == "expired" {
			expired = append(expired, rec)
		} else {
			active = append(active, rec)
		}
	}
	sort.SliceStable(active, func(i, j int) bool { return s.compareLocked(active[i], active[j]) < 0 })
	sort.SliceStable(resting, func(i, j int) bool { return resting[i].RestUntil < resting[j].RestUntil })
	return append(append(active, expired...), resting...)
}

func tierOf(used float64) int {
	if used >= usedSpent {
		return 2
	}
	if used >= usedLow {
		return 1
	}
	return 0
}

func rankOf(rec Account) (tier int, lapse int64, used float64) {
	lapse = int64(1<<62 - 1)
	if rec.Usage == nil {
		return 0, lapse, 0
	}
	var plannedUsed float64
	for _, w := range rec.Usage.Windows {
		if w.Used != nil && *w.Used > used {
			used = *w.Used
		}
		if w.RunsOutAt != nil {
			if t := parseBeijing(*w.RunsOutAt); t > 0 && t < lapse {
				lapse = t
			}
		}
		if !w.Aside && w.Used != nil && *w.Used > plannedUsed {
			plannedUsed = *w.Used
		}
	}
	return tierOf(plannedUsed), lapse, used
}

func (s *Service) compareLocked(a, b Account) int {
	ta, la, ua := rankOf(a)
	tb, lb, ub := rankOf(b)
	if ta != tb {
		return ta - tb
	}
	if la != lb {
		if la < lb {
			return -1
		}
		return 1
	}
	if ua != ub {
		if ua < ub {
			return -1
		}
		return 1
	}
	pa, pb := 1, 1
	if a.ID == s.preferred {
		pa = 0
	}
	if b.ID == s.preferred {
		pb = 0
	}
	if pa != pb {
		return pa - pb
	}
	if a.CreatedAt < b.CreatedAt {
		return -1
	}
	if a.CreatedAt > b.CreatedAt {
		return 1
	}
	return 0
}

func (s *Service) recordLocked(id string) *Account {
	for i := range s.accounts {
		if s.accounts[i].ID == id {
			return &s.accounts[i]
		}
	}
	return nil
}

func (s *Service) mutate(id string, fn func(*Account)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.recordLocked(id)
	if rec == nil {
		return false
	}
	fn(rec)
	rec.UpdatedAt = s.now()
	if err := s.repo.save(s.accounts); err != nil {
		s.log.Warn("saving the WorkBuddy account failed", "err", err)
	}
	return true
}

func (s *Service) updateAuth(id string, creds Credentials) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.recordLocked(id)
	if rec == nil {
		return
	}
	rec.Access, rec.Refresh = creds.Access, creds.Refresh
	rec.Expires, rec.RefreshExpiresAt = creds.Expires, creds.RefreshExpiresAt
	rec.Domain, rec.TokenType = creds.Domain, creds.TokenType
	rec.EnterpriseID = creds.EnterpriseID
	if creds.Type == AuthAPI {
		rec.APIKey = creds.Key
	}
	rec.Status, rec.StatusMessage = "ok", ""
	rec.UpdatedAt = s.now()
	s.noteAnsweredLocked(id)
	_ = s.repo.save(s.accounts)
}

func (s *Service) setStatus(id, status, message string) {
	_ = s.mutate(id, func(a *Account) {
		a.Status = status
		a.StatusMessage = message
	})
}

func (s *Service) removeAccountLocked(id string) {
	out := s.accounts[:0]
	for _, rec := range s.accounts {
		if rec.ID != id {
			out = append(out, rec)
		}
	}
	s.accounts = out
}

// ---- sessions and selection -----------------------------------------------------

func (s *Service) sessionFor(rec Account) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess := s.sessions[rec.ID]; sess != nil {
		return sess
	}
	id := rec.ID
	sess := NewSession(s.client, s.salt, id, s.extras, rec.Credentials(), func(c Credentials) {
		s.updateAuth(id, c)
		s.changed()
	})
	s.sessions[id] = sess
	return sess
}

// deliverable is an account that is not resting or expired and whose channel
// can be built.
func (s *Service) deliverable(rec Account, at int64) *Session {
	if rec.RestUntil > at || rec.Status == "expired" {
		return nil
	}
	return s.sessionFor(rec)
}

func (s *Service) noteAnsweredLocked(id string) {
	delete(s.rateStrikes, id)
	delete(s.unknownStrikes, id)
}

func (s *Service) noteStick(session, accountID string, at int64) {
	if session == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sticks[session] = stick{accountID: accountID, at: at}
	if len(s.sticks) <= stickMax {
		return
	}
	oldKey, oldest := "", int64(1<<62-1)
	for key, st := range s.sticks {
		if st.at < oldest {
			oldKey, oldest = key, st.at
		}
	}
	if oldKey != "" {
		delete(s.sticks, oldKey)
	}
}

func (s *Service) stuckRecord(session string, at int64) *Account {
	if session == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.sticks[session]
	if !ok {
		return nil
	}
	if at-st.at > int64(stickTTL/time.Millisecond) {
		delete(s.sticks, session)
		return nil
	}
	for i := range s.accounts {
		if s.accounts[i].ID == st.accountID {
			rec := s.accounts[i]
			return &rec
		}
	}
	return nil
}

// proxyAccounts is the list handed to one proxy request.
func (s *Service) proxyAccounts(session string) (ProxyAccounts, error) {
	at := s.now()
	s.mu.Lock()
	records := s.orderedLocked(at)
	usable := make([]Account, 0)
	resting := make([]Account, 0)
	for _, rec := range records {
		if rec.RestUntil <= at {
			usable = append(usable, rec)
		} else {
			resting = append(resting, rec)
		}
	}
	s.mu.Unlock()
	stuck := s.stuckRecord(session, at)
	var handed []ProxyAccount
	promoted := false
	var stuckSession *Session
	if stuck != nil {
		stuckSession = s.deliverable(*stuck, at)
		if stuckSession != nil {
			promoted = true
			handed = append(handed, ProxyAccount{ID: stuck.ID, Session: stuckSession})
		}
	}
	for _, rec := range usable {
		if promoted && rec.ID == stuck.ID {
			continue
		}
		handed = append(handed, ProxyAccount{ID: rec.ID, Session: s.sessionFor(rec)})
	}
	if len(handed) > 0 {
		return ProxyAccounts{Accounts: handed}, nil
	}
	if len(resting) == 0 {
		return ProxyAccounts{}, nil
	}
	soonest := resting[0]
	s.mu.Lock()
	lastProbe := s.probeAt[soonest.ID]
	s.mu.Unlock()
	if at-lastProbe < int64(restProbe/time.Millisecond) {
		return ProxyAccounts{RestingUntil: soonest.RestUntil}, nil
	}
	s.mu.Lock()
	s.probeAt[soonest.ID] = at
	s.mu.Unlock()
	return ProxyAccounts{Accounts: []ProxyAccount{{ID: soonest.ID, Session: s.sessionFor(soonest)}}}, nil
}

// ---- failures --------------------------------------------------------------------

func (s *Service) strikeRestMs(strikes map[string]strike, id string, at int64, base, max time.Duration) time.Duration {
	prev, ok := strikes[id]
	fresh := !ok || at-prev.until > int64(restForget/time.Millisecond)
	n := 0
	if !fresh {
		n = prev.n
	}
	ms := base
	for i := 0; i < n && ms < max; i++ {
		ms *= 2
	}
	if ms > max {
		ms = max
	}
	strikes[id] = strike{n: n + 1, until: at + int64(ms/time.Millisecond)}
	return ms
}

func (s *Service) restMsOf(id string, f Failure) (time.Duration, bool) {
	at := s.now()
	var named time.Duration
	hasNamed := false
	if f.ResetAt > at {
		named = time.Duration(f.ResetAt-at) * time.Millisecond
		if named < time.Minute {
			named = time.Minute
		}
		hasNamed = true
	}
	atLeast := func(base time.Duration) time.Duration {
		if hasNamed && named > base {
			return named
		}
		return base
	}
	switch f.Kind {
	case FailSignIn:
		return 0, false
	case FailRestricted:
		return atLeast(restRestricted), true
	case FailExhausted:
		return atLeast(restExhausted), true
	case FailUnknown:
		s.mu.Lock()
		d := s.strikeRestMs(s.unknownStrikes, id, at, restUnknown, restUnknownMax)
		s.mu.Unlock()
		return d, true
	case FailModelState:
		return 0, false
	}
	if hasNamed {
		return named, true
	}
	s.mu.Lock()
	d := s.strikeRestMs(s.rateStrikes, id, at, restRateLimit, restRateMax)
	s.mu.Unlock()
	return d, true
}

func restReasonOf(kind FailureKind) string {
	switch kind {
	case FailSignIn:
		return msgNeedSignIn
	case FailRestricted:
		return msgAccountRestricted
	case FailExhausted:
		return msgCreditsExhausted
	case FailRateLimit:
		return msgTooManyRequests
	case FailModelState:
		return msgModelUnavailable
	default:
		return msgUpstreamSilent
	}
}

func (s *Service) noteAccountFailure(id string, f Failure) {
	if f.Kind == FailSignIn {
		s.noteSignInFailure(id, f)
		return
	}
	rest, ok := s.restMsOf(id, f)
	if ok && rest > 0 {
		at := s.now()
		until := at + int64(rest/time.Millisecond)
		s.mu.Lock()
		if rec := s.recordLocked(id); rec != nil {
			if until > rec.RestUntil {
				rec.RestUntil = until
				rec.RestReason = restReasonOf(f.Kind)
				rec.UpdatedAt = at
			}
			_ = s.repo.save(s.accounts)
		}
		s.probeAt[id] = at
		s.mu.Unlock()
		s.log.Warn("WorkBuddy account resting", "account", id, "kind", f.Kind, "status", f.Status, "restMs", rest.Milliseconds())
	}
	s.changed()
}

func (s *Service) noteSignInFailure(id string, f Failure) {
	switch f.SignIn {
	case "kept":
		s.log.Warn("WorkBuddy rejected the request, but the account is still valid", "account", id, "status", f.Status)
		return
	case "renewed":
		s.setStatus(id, "ok", "")
		s.clearRest(id)
		s.mu.Lock()
		s.noteAnsweredLocked(id)
		s.mu.Unlock()
		s.changed()
		return
	}
	s.setStatus(id, "expired", msgSignInRejected)
	s.clearRest(id)
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
	s.log.Error("WorkBuddy account sign-in expired", "event", "workbuddy.auth.lost", "account", id, "status", f.Status)
	s.changed()
}

func (s *Service) clearRest(id string) {
	_ = s.mutate(id, func(a *Account) {
		a.RestUntil = 0
		a.RestReason = ""
	})
}

// ---- catalogue and provider -------------------------------------------------------

func (s *Service) chatModels() []Model {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Model, 0, len(s.modelsCache))
	for _, m := range s.modelsCache {
		out = append(out, m)
	}
	return out
}

func (s *Service) catalogueAccount() *Credentials {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.now()
	ordered := s.orderedLocked(at)
	seen := map[string]bool{}
	var pick []string
	if s.preferred != "" {
		pick = append(pick, s.preferred)
		seen[s.preferred] = true
	}
	for _, rec := range ordered {
		if !seen[rec.ID] {
			pick = append(pick, rec.ID)
		}
	}
	for _, id := range pick {
		rec := s.recordLocked(id)
		if rec == nil || rec.Status == "expired" {
			continue
		}
		c := rec.Credentials()
		return &c
	}
	return nil
}

func (s *Service) loadCatalogue() {
	creds := s.catalogueAccount()
	var list []Model
	var err error
	if creds != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		list, err = s.client.liveModels(ctx, *creds)
		cancel()
	}
	if err != nil || len(list) == 0 {
		list = staticModels()
	}
	s.mu.Lock()
	s.modelsCache = list
	s.mu.Unlock()
}

func (s *Service) startServer() error {
	s.mu.Lock()
	if s.proxy != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	p, err := StartProxy(ProxyOptions{
		Secret:            randomHex(24),
		Upstream:          s.client.baseURL,
		Extras:            s.extras,
		Accounts:          s.proxyAccounts,
		Models:            s.chatModels,
		OnAccountFailure:  s.noteAccountFailure,
		OnAccountRenewed:  s.noteAccountRenewed,
		OnAccountAnswered: s.noteAccountAnswered,
		Log: func(message string, data map[string]any) {
			args := make([]any, 0, len(data)*2)
			for k, v := range data {
				args = append(args, k, v)
			}
			s.log.Warn(message, args...)
		},
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.proxy = p
	s.mu.Unlock()
	return nil
}

func (s *Service) noteAccountAnswered(id, session string) {
	at := s.now()
	s.mu.Lock()
	s.noteAnsweredLocked(id)
	delete(s.probeAt, id)
	var clear bool
	if rec := s.recordLocked(id); rec != nil && rec.RestUntil > at {
		rec.RestUntil, rec.RestReason = 0, ""
		clear = true
	}
	if clear {
		_ = s.repo.save(s.accounts)
	}
	s.mu.Unlock()
	s.noteStick(session, id, at)
	if clear {
		s.changed()
	}
}

func (s *Service) noteAccountRenewed(id string) {
	s.mu.Lock()
	s.noteAnsweredLocked(id)
	if rec := s.recordLocked(id); rec != nil {
		rec.RestUntil, rec.RestReason = 0, ""
		rec.Status, rec.StatusMessage = "ok", ""
		rec.UpdatedAt = s.now()
		_ = s.repo.save(s.accounts)
	}
	s.mu.Unlock()
	s.changed()
}

func (s *Service) stopServer(removeProvider bool) {
	s.mu.Lock()
	p := s.proxy
	s.proxy = nil
	registered := s.registered
	s.mu.Unlock()
	if p != nil {
		p.Stop()
	}
	if !removeProvider || !registered {
		return
	}
	if s.deps.RemoveModels != nil {
		if err := s.deps.RemoveModels(); err != nil {
			s.log.Warn("removing the WorkBuddy provider failed", "err", err)
			return
		}
	}
	s.mu.Lock()
	s.registered = false
	s.repo.setSetting(keyRegistered, "0")
	s.mu.Unlock()
}

// ensureProvider writes the running proxy into the model list.
func (s *Service) ensureProvider() error {
	s.mu.Lock()
	chat := append([]Model(nil), s.modelsCache...)
	s.mu.Unlock()
	if len(chat) == 0 {
		return errors.New(msgNoModels)
	}
	if len(s.chatModels()) == 0 {
		return errors.New(msgNoChatModels)
	}
	s.mu.Lock()
	p := s.proxy
	s.mu.Unlock()
	if p == nil {
		return errors.New(msgProxyNotRunning)
	}
	if s.deps.RegisterModels != nil {
		if err := s.deps.RegisterModels(p.BaseURL, chat); err != nil {
			return err
		}
	}
	s.mu.Lock()
	if !s.registered {
		s.registered = true
		s.repo.setSetting(keyRegistered, "1")
	}
	s.providerState = "registered"
	s.providerMessage = ""
	s.mu.Unlock()
	return nil
}

// Sync reconciles the proxy and the model list with the current state.
func (s *Service) Sync() error {
	s.syncMu.Lock()
	err := s.syncOnce()
	s.syncMu.Unlock()
	s.changed()
	return err
}

func (s *Service) syncOnce() error {
	s.mu.Lock()
	enabled := s.enabled
	count := len(s.accounts)
	cache := s.modelsCache
	s.mu.Unlock()
	if !enabled {
		s.stopServer(true)
		s.mu.Lock()
		s.providerState, s.providerMessage = "disabled", ""
		s.mu.Unlock()
		return nil
	}
	if count == 0 {
		s.stopServer(true)
		s.mu.Lock()
		s.providerState, s.providerMessage = "missing", msgSignInFirst
		s.mu.Unlock()
		return nil
	}
	if cache == nil {
		s.loadCatalogue()
	}
	if err := s.startServer(); err != nil {
		s.mu.Lock()
		s.providerState, s.providerMessage = "error", err.Error()
		s.mu.Unlock()
		return err
	}
	if err := s.ensureProvider(); err != nil {
		s.mu.Lock()
		s.providerState, s.providerMessage = "error", err.Error()
		s.mu.Unlock()
		s.log.Warn("registering the WorkBuddy provider failed", "err", err)
		return err
	}
	return nil
}

// ---- login ------------------------------------------------------------------------

// StartBrowserLogin begins a browser sign-in. accountID is the account to
// replace, or "" for a new one.
func (s *Service) StartBrowserLogin(accountID string) (string, string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	signIn, err := s.client.StartSignIn(ctx)
	cancel()
	if err != nil {
		return "", "", "", err
	}
	loginID := randomHex(16)
	runCtx, runCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	s.mu.Lock()
	s.logins[loginID] = &loginAttempt{accountID: accountID, cancel: runCancel}
	s.mu.Unlock()
	if s.deps.EmitLogin != nil {
		s.deps.EmitLogin(LoginEvent{LoginID: loginID, State: LoginWaiting, Message: signIn.Instructions})
	}
	go func() {
		creds, err := s.client.WaitSignIn(runCtx, signIn)
		runCancel()
		s.mu.Lock()
		attempt := s.logins[loginID]
		delete(s.logins, loginID)
		s.mu.Unlock()
		if attempt != nil && attempt.cancelled {
			return
		}
		if err != nil {
			if s.deps.EmitLogin != nil {
				s.deps.EmitLogin(LoginEvent{LoginID: loginID, State: LoginFailed, Message: err.Error()})
			}
			return
		}
		id := s.finishLogin(attempt, creds)
		if s.deps.EmitLogin != nil {
			s.deps.EmitLogin(LoginEvent{LoginID: loginID, State: LoginDone, AccountID: id})
		}
		s.changed()
		s.refreshAccount(id)
		s.mu.Lock()
		s.modelsCache = nil
		s.mu.Unlock()
		if err := s.Sync(); err != nil {
			s.log.Warn("starting the WorkBuddy proxy after sign-in failed", "err", err)
		}
	}()
	return loginID, signIn.URL, signIn.Instructions, nil
}

// CancelLogin abandons a browser sign-in. The attempt stays in the map until
// its waiter sees the flag, so a callback that already returned cannot create
// an account after the user cancelled.
func (s *Service) CancelLogin(loginID string) {
	s.mu.Lock()
	attempt := s.logins[loginID]
	if attempt != nil {
		attempt.cancelled = true
		attempt.cancel()
	}
	s.mu.Unlock()
	if attempt != nil && s.deps.EmitLogin != nil {
		s.deps.EmitLogin(LoginEvent{LoginID: loginID, State: LoginFailed, Message: msgLoginCancelled})
	}
}

func (s *Service) finishLogin(attempt *loginAttempt, creds Credentials) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.now()
	label := creds.AccountID
	if label == "" {
		if creds.UID != "" {
			label = creds.UID
		} else {
			label = siteName
		}
	}
	var existing *Account
	if attempt != nil && attempt.accountID != "" {
		existing = s.recordLocked(attempt.accountID)
	}
	if existing == nil && creds.UID != "" {
		for i := range s.accounts {
			if s.accounts[i].UID == creds.UID && s.accounts[i].Label == label {
				existing = &s.accounts[i]
				break
			}
		}
	}
	if existing != nil {
		existing.Label = label
		existing.UID = creds.UID
		existing.AuthType = creds.Type
		existing.Access, existing.Refresh = creds.Access, creds.Refresh
		existing.Expires, existing.RefreshExpiresAt = creds.Expires, creds.RefreshExpiresAt
		existing.Domain, existing.TokenType = creds.Domain, creds.TokenType
		existing.EnterpriseID = creds.EnterpriseID
		if creds.Type == AuthAPI {
			existing.APIKey = creds.Key
		}
		existing.Status, existing.StatusMessage = "ok", ""
		existing.RestUntil, existing.RestReason = 0, ""
		existing.UpdatedAt = at
		delete(s.sessions, existing.ID)
		s.noteAnsweredLocked(existing.ID)
		s.rememberPreferredLocked(existing.ID)
		_ = s.repo.save(s.accounts)
		return existing.ID
	}
	id := randomHex(16)
	s.accounts = append(s.accounts, Account{
		ID: id, Label: label, UID: creds.UID, AuthType: creds.Type,
		Access: creds.Access, Refresh: creds.Refresh, Expires: creds.Expires,
		RefreshExpiresAt: creds.RefreshExpiresAt, Domain: creds.Domain,
		TokenType: creds.TokenType, EnterpriseID: creds.EnterpriseID,
		APIKey: func() string {
			if creds.Type == AuthAPI {
				return creds.Key
			}
			return ""
		}(),
		Status: "ok", CreatedAt: at, UpdatedAt: at,
	})
	s.rememberPreferredLocked(id)
	_ = s.repo.save(s.accounts)
	return id
}

func (s *Service) rememberPreferredLocked(id string) {
	if s.preferred != "" {
		if rec := s.recordLocked(s.preferred); rec != nil {
			return
		}
	}
	s.preferred = id
	s.repo.setSetting(keyPreferred, id)
}

// ---- account actions ----------------------------------------------------------------

// RemoveAccount deletes an account and its tokens from this machine.
func (s *Service) RemoveAccount(id string) error {
	s.mu.Lock()
	if s.recordLocked(id) == nil {
		s.mu.Unlock()
		return errors.New(msgAccountMissing)
	}
	s.removeAccountLocked(id)
	delete(s.sessions, id)
	if s.preferred == id {
		s.preferred = ""
		if len(s.accounts) > 0 {
			s.preferred = s.accounts[0].ID
		}
		s.repo.setSetting(keyPreferred, s.preferred)
	}
	s.modelsCache = nil
	_ = s.repo.save(s.accounts)
	s.mu.Unlock()
	s.changed()
	return s.Sync()
}

// SetPreferred marks one account as the first choice.
func (s *Service) SetPreferred(id string) error {
	s.mu.Lock()
	if s.recordLocked(id) == nil {
		s.mu.Unlock()
		return errors.New(msgAccountMissing)
	}
	s.preferred = id
	s.repo.setSetting(keyPreferred, id)
	s.mu.Unlock()
	s.changed()
	return nil
}

// SetEnabled turns the local proxy on or off.
func (s *Service) SetEnabled(on bool) (Snapshot, error) {
	s.mu.Lock()
	s.enabled = on
	s.repo.setSetting(keyEnabled, boolSetting(on))
	s.mu.Unlock()
	err := s.Sync()
	s.changed()
	return s.Snapshot(), err
}

// SetAutoCheckin turns the daily check-in loop on or off.
func (s *Service) SetAutoCheckin(on bool) (Snapshot, error) {
	s.mu.Lock()
	s.auto = on
	s.repo.setSetting(keyAuto, boolSetting(on))
	s.mu.Unlock()
	if on {
		go s.autoCheckinAll()
	}
	s.changed()
	return s.Snapshot(), nil
}

// RepairProvider removes and re-registers the models, and re-reads the
// account's catalogue.
func (s *Service) RepairProvider() (Snapshot, error) {
	s.stopServer(true)
	s.mu.Lock()
	s.providerState, s.providerMessage = "missing", ""
	s.modelsCache = nil
	s.mu.Unlock()
	err := s.Sync()
	s.changed()
	return s.Snapshot(), err
}

// RefreshUsage reads credits for one account, or every account when id is "".
func (s *Service) RefreshUsage(id string) (Snapshot, error) {
	s.mu.Lock()
	var records []Account
	for _, rec := range s.accounts {
		if id == "" || rec.ID == id {
			records = append(records, rec)
		}
	}
	s.mu.Unlock()
	if id != "" && len(records) == 0 {
		return s.Snapshot(), errors.New(msgAccountMissing)
	}
	var wg sync.WaitGroup
	for _, rec := range records {
		rec := rec
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.refreshUsageRecord(rec)
		}()
	}
	wg.Wait()
	s.changed()
	return s.Snapshot(), nil
}

func (s *Service) refreshAccount(id string) {
	s.mu.Lock()
	found := false
	var copy Account
	if rec := s.recordLocked(id); rec != nil {
		copy, found = *rec, true
	}
	s.mu.Unlock()
	if !found {
		return
	}
	s.refreshUsageRecord(copy)
	s.changed()
}

func (s *Service) refreshUsageRecord(rec Account) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	usage, err := s.sessionFor(rec).Usage(ctx)
	cancel()
	at := s.now()
	if err != nil {
		s.log.Warn("reading WorkBuddy credits failed", "account", rec.ID, "err", err)
		_ = s.mutate(rec.ID, func(a *Account) {
			a.Status, a.StatusMessage = "error", err.Error()
		})
		return
	}
	_ = s.mutate(rec.ID, func(a *Account) {
		a.Usage, a.UsageAt = &usage, &at
		if usage.Plan != nil {
			a.Plan = *usage.Plan
		}
		if usage.SignIn != nil && *usage.SignIn == "expired" {
			a.Status = "expired"
			a.StatusMessage = msgLoginExpired
			return
		}
		if usage.Error != nil {
			return
		}
		a.Status, a.StatusMessage = "ok", ""
		blocked := false
		for _, w := range usage.Windows {
			if w.Refused {
				blocked = true
				break
			}
		}
		if !blocked && a.RestUntil > at {
			a.RestUntil, a.RestReason = 0, ""
		}
	})
}

// Checkin claims one account's daily credits now.
func (s *Service) Checkin(id string) (Checkin, error) {
	s.checkinMu.Lock()
	defer s.checkinMu.Unlock()
	s.mu.Lock()
	rec := s.recordLocked(id)
	var copy Account
	if rec != nil {
		copy = *rec
	}
	s.mu.Unlock()
	if rec == nil {
		return Checkin{}, errors.New(msgAccountMissing)
	}
	return s.checkinRecord(copy, true)
}

func (s *Service) checkinRecord(rec Account, manual bool) (Checkin, error) {
	at := s.now()
	if rec.AuthType == AuthAPI {
		result := Checkin{Day: localDay(at), At: at, Outcome: CheckinIneligible, Message: msgAPIKeyNoCheckin}
		_ = s.mutate(rec.ID, func(a *Account) { a.Checkin = &result })
		s.changed()
		return result, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	result, err := s.sessionFor(rec).Checkin(ctx)
	cancel()
	if err != nil {
		s.log.Warn("WorkBuddy check-in failed", "account", rec.ID, "err", err)
		if !manual {
			failed := Checkin{
				Day: localDay(at), At: at, Outcome: CheckinFailed,
				Message: err.Error(), NextTryAt: at + int64(checkinRetry/time.Millisecond),
			}
			_ = s.mutate(rec.ID, func(a *Account) { a.Checkin = &failed })
			s.changed()
		}
		return Checkin{}, err
	}
	result.Day = localDay(at)
	result.At = at
	result.NextTryAt = checkinNextTryAt(result.Outcome, at)
	_ = s.mutate(rec.ID, func(a *Account) { a.Checkin = &result })
	if result.Outcome == CheckinClaimed || result.Outcome == CheckinDone {
		_ = s.mutate(rec.ID, func(a *Account) { a.Status, a.StatusMessage = "ok", "" })
		go s.refreshAccount(rec.ID)
	}
	s.changed()
	return result, nil
}

func localDay(at int64) string {
	return time.UnixMilli(at).In(beijingZone()).Format("2006-01-02")
}

func beijingHour(at int64) int {
	return time.UnixMilli(at).In(beijingZone()).Hour()
}

func checkinNextTryAt(outcome CheckinOutcome, at int64) int64 {
	retry := int64(checkinRetry / time.Millisecond)
	switch outcome {
	case CheckinFailed:
		return at + retry
	case CheckinIneligible, CheckinInactive:
		if beijingHour(at) < checkinSureHour {
			return at + retry
		}
	}
	return 0
}

func checkinDue(rec Account, day string, at int64) bool {
	c := rec.Checkin
	if c == nil || c.Day != day {
		return true
	}
	if c.Outcome == CheckinDone || c.Outcome == CheckinClaimed {
		return false
	}
	return at >= c.NextTryAt
}

func (s *Service) autoCheckinAll() {
	s.checkinMu.Lock()
	defer s.checkinMu.Unlock()
	s.mu.Lock()
	auto := s.auto
	records := append([]Account(nil), s.accounts...)
	s.mu.Unlock()
	if !auto {
		return
	}
	at := s.now()
	day := localDay(at)
	for _, rec := range records {
		if rec.AuthType != AuthOAuth || !checkinDue(rec, day, at) {
			continue
		}
		_, _ = s.checkinRecord(rec, false)
	}
}

func boolSetting(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

// String names the plugin in logs.
func (s *Service) String() string { return PluginID }

// ProfileIDs returns the model profile IDs the proxy registered last time.
func (s *Service) ProfileIDs() []string { return s.repo.profileIDs() }

// SetProfileIDs records the model profile IDs the proxy registered.
func (s *Service) SetProfileIDs(ids []string) { s.repo.setProfileIDs(ids) }
