package workbuddy

// WorkBuddy protocol client: the parts of
// packages/workbuddy-client/src/plugin/workbuddy.ts that sign-in, token
// refresh, the model catalogue, credits and check-in need. The constants and
// headers are the desktop client's own; WorkBuddy has no public API.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The China build. WorkBuddy AI (www.workbuddy.ai) is not proxied: the
// product only signs in to copilot.tencent.com.
const (
	defaultSiteAPI = "https://copilot.tencent.com"

	siteName    = "WorkBuddy"
	siteAuthID  = "workbuddy-desktop"
	siteApp     = "5.9.3"
	siteCLI     = "2.165.0"
	siteRuntime = "local-agent"
	siteKeysURL = "https://www.workbuddy.cn/profile/keys"

	openAISDK = "6.25.0"
	nodeVer   = "v22.21.1"

	// earlyRefreshMS refreshes a token this close to its end before a request.
	earlyRefreshMS = int64(60 * 1000)
	// leadRefreshMS is the point magpie renews a browser sign-in ahead of time.
	leadRefreshMS = int64(5 * 60 * 1000)
)

// staticModels is the China build's own catalogue, used until an account's
// live list is read and whenever /v3/config cannot be read.
// [id, name, context, efforts]
type modelSpec struct {
	id, name string
	context  int
	efforts  []string
}

// modelSpecs is the China build's own catalogue. It is built per call so the
// package keeps no mutable state.
func modelSpecs() []modelSpec {
	return []modelSpec{
		{"auto", "Auto", 168000, nil},
		{"hy4-preview-f", "Hy4 preview", 1000000, []string{"high"}},
		{"hy3", "Hy3", 192000, []string{"low", "high"}},
		{"hy3-x", "Hy3-X", 192000, []string{"low", "high"}},
		{"deepseek-v4.1-flash", "Deepseek-V4.1-Flash", 1000000, []string{"none", "low", "high", "max"}},
		{"glm-5.3", "GLM-5.3", 1000000, []string{"low", "high", "max"}},
		{"glm-5.3-flash", "GLM-5.3-Flash", 1000000, []string{"low", "high", "max"}},
		{"glm-5.2", "GLM-5.2", 1000000, []string{"high", "xhigh"}},
		{"glm-5.1", "GLM-5.1", 200000, nil},
		{"glm-5v-turbo", "GLM-5v-Turbo", 200000, nil},
		{"minimax-m3", "MiniMax-M3", 512000, nil},
		{"kimi-k3-1", "Kimi-K3", 1000000, []string{"low", "high", "xhigh"}},
		{"kimi-k2.7", "Kimi-K2.7-Code", 256000, nil},
		{"kimi-k2.6", "Kimi-K2.6", 256000, nil},
		{"deepseek-v4-pro", "Deepseek-V4-Pro", 1000000, []string{"none", "high", "xhigh"}},
	}
}

func staticModels() []Model {
	out := make([]Model, 0, len(modelSpecs()))
	for _, spec := range modelSpecs() {
		out = append(out, Model{
			ID: spec.id, Name: spec.name, ContextWindow: spec.context,
			Reasoning: len(spec.efforts) > 0, Vision: spec.id != "auto",
			Efforts: spec.efforts,
		})
	}
	return out
}

// Error is a WorkBuddy business or HTTP error.
type Error struct {
	Code         int
	Status       int
	Message      string
	Bare         bool // the refresh token itself was refused
	InvalidToken bool // the front door refused the access token itself
}

func (e *Error) Error() string { return e.Message }

func wbErr(message string, code, status int) *Error {
	return &Error{Message: message, Code: code, Status: status}
}

// client is the process-wide HTTP seam. Direct first; when the machine has an
// HTTP(S)_PROXY (a VPN client's leftover), one retry through it if the direct
// connection never got an answer. Domestic hosts are faster direct and some
// proxy exits reset connections.
type client struct {
	baseURL string
	direct  *http.Client
	env     *http.Client
}

// newClient builds the HTTP seam. A caller may point it at a local server;
// production always uses defaultSiteAPI.
func newClient(baseURL ...string) *client {
	base := defaultSiteAPI
	if len(baseURL) > 0 && baseURL[0] != "" {
		base = baseURL[0]
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	envTransport := http.DefaultTransport.(*http.Transport).Clone()
	envTransport.Proxy = http.ProxyFromEnvironment
	return &client{
		baseURL: base,
		direct:  &http.Client{Transport: transport},
		env:     &http.Client{Transport: envTransport},
	}
}

func envProxyConfigured() bool {
	req, _ := http.NewRequest(http.MethodGet, "https://copilot.tencent.com", nil)
	u, err := http.ProxyFromEnvironment(req)
	return err == nil && u != nil
}

func connectionFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return true
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return true
	}
	return strings.Contains(err.Error(), "connection reset") ||
		strings.Contains(err.Error(), "connection refused") ||
		strings.Contains(err.Error(), "no such host")
}

// send performs one request. body is replayed for the proxy fallback.
func (c *client) send(ctx context.Context, method, url string, headers http.Header, body []byte) (*http.Response, error) {
	makeReq := func(cl *http.Client) (*http.Response, error) {
		var rd io.Reader
		if body != nil {
			rd = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, url, rd)
		if err != nil {
			return nil, err
		}
		for k, vs := range headers {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		return cl.Do(req)
	}
	res, err := makeReq(c.direct)
	if err == nil {
		return res, nil
	}
	if !envProxyConfigured() || !connectionFailure(err) || ctx.Err() != nil {
		return nil, err
	}
	return makeReq(c.env)
}

// envelope is WorkBuddy's {code,msg,data} reply.
type envelope struct {
	Code    json.Number `json:"code"`
	Msg     string      `json:"msg"`
	Message string      `json:"message"`
	Error   struct {
		Message string      `json:"message"`
		Code    json.Number `json:"code"`
	} `json:"error"`
	Data json.RawMessage `json:"data"`
}

func parseEnvelope(raw []byte) (envelope, error) {
	var env envelope
	if len(raw) == 0 {
		return env, nil
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return env, err
	}
	return env, nil
}

func envCode(env envelope) int {
	if n, err := env.Code.Int64(); err == nil {
		return int(n)
	}
	return 0
}

func statusText(n int) string {
	if s := http.StatusText(n); s != "" {
		return s
	}
	return fmt.Sprintf("HTTP %d", n)
}

// call asks WorkBuddy's plugin API, which answers {code,msg,data}; a code but
// 0 is an error. data is decoded into dst when dst is not nil.
func (c *client) call(ctx context.Context, method, path string, headers map[string]string, body any, dst any) error {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
	}
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Accept", "application/json")
	h.Set("User-Agent", "WorkBuddy/"+siteApp)
	for k, v := range headers {
		h.Set(k, v)
	}
	timeout, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := c.send(timeout, method, c.baseURL+path, h, raw)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	env, _ := parseEnvelope(payload)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		code := envCode(env)
		why := env.Msg
		if why == "" {
			why = env.Message
		}
		if why == "" {
			why = env.Error.Message
		}
		if why == "" {
			why = strings.TrimSpace(string(payload))
		}
		if len(why) > 200 {
			why = why[:200]
		}
		if why == "" {
			why = statusText(res.StatusCode)
		}
		return &Error{Message: fmt.Sprintf("%s: %s (HTTP %d)", siteName, why, res.StatusCode), Code: code, Status: res.StatusCode}
	}
	if code := envCode(env); code != 0 {
		msg := env.Msg
		if msg == "" {
			msg = fmt.Sprintf("error %d", code)
		}
		return &Error{Message: fmt.Sprintf("%s: %s (%d)", siteName, msg, code), Code: code, Status: res.StatusCode}
	}
	if dst == nil || len(env.Data) == 0 || string(env.Data) == "null" {
		return nil
	}
	return json.Unmarshal(env.Data, dst)
}

// ---- tokens -----------------------------------------------------------------

// tokenGrant is what sign-in and refresh hand back.
type tokenGrant struct {
	AccessToken      string `json:"accessToken"`
	RefreshToken     string `json:"refreshToken"`
	Domain           string `json:"domain"`
	TokenType        string `json:"tokenType"`
	ExpiresAt        int64  `json:"expiresAt"`
	ExpiresIn        int64  `json:"expiresIn"`
	RefreshExpiresAt int64  `json:"refreshExpiresAt"`
	RefreshExpiresIn int64  `json:"refreshExpiresIn"`
}

func mergeGrant(a Credentials, got tokenGrant) Credentials {
	out := a
	if got.AccessToken != "" {
		out.Access = got.AccessToken
	}
	if got.RefreshToken != "" {
		out.Refresh = got.RefreshToken
	}
	if got.Domain != "" {
		out.Domain = got.Domain
	}
	if got.TokenType != "" {
		out.TokenType = got.TokenType
	}
	now := nowMillis()
	if got.ExpiresAt > 0 {
		out.Expires = got.ExpiresAt
	} else if got.ExpiresIn > 0 {
		out.Expires = now + got.ExpiresIn*1000
	}
	if got.RefreshExpiresAt > 0 {
		out.RefreshExpiresAt = got.RefreshExpiresAt
	} else if got.RefreshExpiresIn > 0 {
		out.RefreshExpiresAt = now + got.RefreshExpiresIn*1000
	} else if got.RefreshToken != "" {
		if exp := jwtExpiry(got.RefreshToken); exp > 0 {
			out.RefreshExpiresAt = exp * 1000
		} else {
			out.RefreshExpiresAt = 0
		}
	}
	return out
}

func jwtExpiry(token string) int64 {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return 0
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0
	}
	var claims struct {
		Exp json.Number `json:"exp"`
	}
	if json.Unmarshal(raw, &claims) != nil {
		return 0
	}
	n, _ := claims.Exp.Int64()
	return n
}

func (c Credentials) refreshable() bool {
	return c.Refresh != "" && (c.RefreshExpiresAt == 0 || nowMillis() < c.RefreshExpiresAt)
}

func (c Credentials) expired() bool {
	return c.Expires > 0 && nowMillis() >= c.Expires-earlyRefreshMS
}

func (c Credentials) domain() string {
	if c.Domain != "" {
		return c.Domain
	}
	return "copilot.tencent.com"
}

func (c Credentials) enterpriseHeaders() map[string]string {
	id := strings.TrimSpace(c.EnterpriseID)
	if id == "" {
		return nil
	}
	return map[string]string{"X-Enterprise-Id": id, "X-Tenant-Id": id}
}

// refresh spends the account's refresh token. A refusal of the token itself
// is marked Bare so a caller can tell "sign in again" from a transient error.
func (c *client) refresh(ctx context.Context, creds Credentials) (Credentials, error) {
	if creds.Refresh == "" {
		return creds, &Error{Message: "这个 WorkBuddy 账号没有刷新令牌，请重新登录", Bare: true}
	}
	headers := map[string]string{
		"X-Refresh-Token":       creds.Refresh,
		"X-Auth-Refresh-Source": "plugin",
		"X-Domain":              creds.domain(),
	}
	for k, v := range creds.enterpriseHeaders() {
		headers[k] = v
	}
	var got tokenGrant
	if err := c.call(ctx, http.MethodPost, "/v2/plugin/auth/token/refresh", headers, map[string]any{}, &got); err != nil {
		var wb *Error
		if errors.As(err, &wb) && (wb.Status == 401 || strings.Contains(wb.Message, "invalid_grant")) {
			wb.Bare = true
		}
		return creds, err
	}
	if got.AccessToken == "" {
		return creds, &Error{Message: "WorkBuddy 没有返回刷新后的令牌", Bare: true}
	}
	return mergeGrant(creds, got), nil
}

// fresh returns credentials with an access token that is not about to end.
// A failed refresh leaves the existing access token there: it may still work.
func (c *client) fresh(ctx context.Context, creds Credentials, save func(Credentials)) (Credentials, error) {
	if creds.Access != "" && !creds.expired() {
		return creds, nil
	}
	if !creds.refreshable() {
		if creds.Access != "" {
			return creds, nil
		}
		return creds, &Error{Message: "WorkBuddy 账号尚未登录，请重新登录", Bare: true}
	}
	next, err := c.refresh(ctx, creds)
	if err != nil {
		if creds.Access != "" {
			return creds, nil
		}
		return creds, err
	}
	if save != nil {
		save(next)
	}
	return next, nil
}

// ---- browser sign-in ----------------------------------------------------------

// StartSignIn asks WorkBuddy for an authorization page.
func (c *client) StartSignIn(ctx context.Context) (*SignIn, error) {
	var out struct {
		State   string `json:"state"`
		AuthURL string `json:"authUrl"`
	}
	headers := map[string]string{
		"X-No-Authorization":   "true",
		"X-No-User-Id":         "true",
		"X-No-Enterprise-Id":   "true",
		"X-No-Department-Info": "true",
	}
	if err := c.call(ctx, http.MethodPost, "/v2/plugin/auth/state?platform=workbuddy", headers, map[string]any{}, &out); err != nil {
		return nil, err
	}
	if out.State == "" || out.AuthURL == "" {
		return nil, errors.New("WorkBuddy 没有返回登录页")
	}
	base, err := url.Parse(out.AuthURL)
	if err != nil || !strings.EqualFold(base.Scheme, "https") {
		return nil, errors.New("WorkBuddy 的登录页不是 https")
	}
	q := base.Query()
	q.Set("version", siteApp)
	q.Set("loginSessionId", randomHex(16))
	base.RawQuery = q.Encode()
	return &SignIn{
		URL:          base.String(),
		Instructions: "在浏览器里完成 WorkBuddy 登录；完成后会自动回到这里。",
		state:        out.State,
	}, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", nowMillis())
	}
	return hex.EncodeToString(b)
}

// WaitSignIn polls the authorization result, then the account it signed in.
// The caller runs this in the background and renders progress in the dialog.
func (c *client) WaitSignIn(ctx context.Context, signIn *SignIn) (Credentials, error) {
	deadline := time.Now().Add(5 * time.Minute)
	state := encodeQuery(signIn.state)
	var token tokenGrant
	var gotToken bool
	for !gotToken {
		if time.Now().After(deadline) {
			return Credentials{}, errors.New("WorkBuddy 登录超时")
		}
		err := c.call(ctx, http.MethodGet, "/v2/plugin/auth/token?state="+state, nil, nil, &token)
		if err == nil {
			gotToken = true
			break
		}
		var wb *Error
		if !errors.As(err, &wb) || !(wb.Code == 11217 || wb.Status == 408 || wb.Status == 429) {
			return Credentials{}, err
		}
		if !sleepCtx(ctx, time.Second) {
			return Credentials{}, ctx.Err()
		}
	}
	if token.AccessToken == "" {
		return Credentials{}, errors.New("WorkBuddy 没有返回登录令牌")
	}
	creds := mergeGrant(Credentials{}, token)
	var who struct {
		UID          string `json:"uid"`
		Nickname     string `json:"nickname"`
		PhoneNumber  string `json:"phoneNumber"`
		EnterpriseID string `json:"enterpriseId"`
		Type         string `json:"type"`
	}
	whoHeaders := map[string]string{
		"Authorization":      "Bearer " + creds.Access,
		"X-Domain":           creds.domain(),
		"X-No-User-Id":       "true",
		"X-No-Enterprise-Id": "true",
	}
	for {
		if time.Now().After(deadline) {
			return Credentials{}, errors.New("WorkBuddy 登录超时")
		}
		err := c.call(ctx, http.MethodGet, "/v2/plugin/login/account?state="+state, whoHeaders, nil, &who)
		if err == nil {
			break
		}
		var wb *Error
		if !errors.As(err, &wb) || wb.Code != 12151 {
			return Credentials{}, err
		}
		if !sleepCtx(ctx, time.Second) {
			return Credentials{}, ctx.Err()
		}
	}
	creds.UID = who.UID
	ent := c.enterpriseOf(ctx, creds, who.UID, who.EnterpriseID, who.Type)
	creds.EnterpriseID = ent.id
	creds.AccountID = accountName(who.Nickname, who.PhoneNumber, who.UID, ent)
	creds.Type = AuthOAuth
	return creds, nil
}

func encodeQuery(s string) string {
	// state is opaque; escape the few characters a query cannot carry
	r := strings.NewReplacer("%", "%25", "&", "%26", "+", "%2B", "#", "%23", " ", "%20", "?", "%3F", "=", "%3D")
	return r.Replace(s)
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

type enterprise struct{ id, name string }

// enterpriseOf is the team an account signed in as, as WorkBuddy's own client
// merges /login/account with its account list.
func (c *client) enterpriseOf(ctx context.Context, creds Credentials, uid, own, typ string) enterprise {
	own = strings.TrimSpace(own)
	typ = strings.ToLower(strings.TrimSpace(typ))
	if own == "" && (typ == "" || typ == "personal") {
		return enterprise{}
	}
	var list struct {
		Accounts []struct {
			UID            string `json:"uid"`
			EnterpriseID   string `json:"enterpriseId"`
			EnterpriseName string `json:"enterpriseName"`
			Type           string `json:"type"`
			LastLogin      bool   `json:"lastLogin"`
		} `json:"accounts"`
	}
	headers := map[string]string{
		"Authorization": "Bearer " + creds.Access,
		"X-Domain":      creds.domain(),
	}
	listed := c.call(ctx, http.MethodGet, "/v2/plugin/accounts", headers, nil, &list) == nil
	var mine []struct {
		UID            string `json:"uid"`
		EnterpriseID   string `json:"enterpriseId"`
		EnterpriseName string `json:"enterpriseName"`
		Type           string `json:"type"`
		LastLogin      bool   `json:"lastLogin"`
	}
	if listed {
		for _, row := range list.Accounts {
			if row.UID == uid && strings.TrimSpace(row.EnterpriseID) != "" {
				mine = append(mine, row)
			}
		}
	}
	if own != "" {
		name := ""
		for _, row := range mine {
			if strings.TrimSpace(row.EnterpriseID) == own {
				name = strings.TrimSpace(row.EnterpriseName)
				break
			}
		}
		return enterprise{id: own, name: name}
	}
	var same, last []int
	for i, row := range mine {
		if strings.ToLower(strings.TrimSpace(row.Type)) == typ {
			same = append(same, i)
		}
		if row.LastLogin {
			last = append(last, i)
		}
	}
	pick := -1
	switch {
	case len(same) == 1:
		pick = same[0]
	case len(last) == 1:
		pick = last[0]
	case len(mine) == 1:
		pick = 0
	}
	if pick < 0 {
		return enterprise{}
	}
	return enterprise{id: strings.TrimSpace(mine[pick].EnterpriseID), name: strings.TrimSpace(mine[pick].EnterpriseName)}
}

func accountName(nickname, phone, uid string, ent enterprise) string {
	person := nickname
	if person == "" {
		person = phone
	}
	if person == "" {
		person = uid
	}
	if ent.id == "" {
		return person
	}
	team := ent.name
	if team == "" {
		id := ent.id
		if len(id) > 6 {
			id = id[len(id)-6:]
		}
		team = "enterprise " + id
	}
	if person == "" {
		return team
	}
	return person + " · " + team
}

// ---- live catalogue -----------------------------------------------------------

func signHeaders(creds Credentials) http.Header {
	h := http.Header{}
	h.Set("Authorization", "Bearer "+creds.Access)
	h.Set("X-User-Id", creds.UID)
	if creds.Type == AuthAPI {
		h.Set("X-API-Key", creds.Key)
	} else {
		h.Set("X-Domain", creds.domain())
	}
	h.Set("X-Product", "SaaS")
	h.Set("X-IDE-Type", "WorkBuddy")
	h.Set("User-Agent", cliAgent())
	h.Set("X-Requested-With", "XMLHttpRequest")
	h.Set("X-Agent-Intent", "craft")
	h.Set("X-Agent-Purpose", "conversation")
	h.Set("X-IDE-Name", "WorkBuddy")
	h.Set("X-IDE-Version", siteApp)
	for k, v := range creds.enterpriseHeaders() {
		h.Set(k, v)
	}
	return h
}

func cliAgent() string {
	return "WorkBuddy/" + siteApp + " " + siteName + "/" + siteApp + " CLI/" + siteCLI
}

// liveModels reads /v3/config's cli agent list. Only chat models are kept:
// the proxy speaks chat completions, and Claude models would need Messages.
func (c *client) liveModels(ctx context.Context, creds Credentials) ([]Model, error) {
	h := signHeaders(creds)
	h.Set("Accept", "application/json")
	timeout, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := c.send(timeout, http.MethodGet, c.baseURL+"/v3/config", h, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("WorkBuddy 模型目录: HTTP %d", res.StatusCode)
	}
	payload, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	env, err := parseEnvelope(payload)
	if err != nil {
		return nil, err
	}
	if code := envCode(env); code != 0 {
		return nil, fmt.Errorf("WorkBuddy 模型目录: %s (%d)", env.Msg, code)
	}
	var cfg struct {
		Agents []struct {
			Name   string   `json:"name"`
			Models []string `json:"models"`
		} `json:"agents"`
		Models []struct {
			ID              string `json:"id"`
			Name            string `json:"name"`
			MaxInputTokens  int    `json:"maxInputTokens"`
			MaxOutputTokens int    `json:"maxOutputTokens"`
			SupportsImages  bool   `json:"supportsImages"`
			OnlyReasoning   bool   `json:"onlyReasoning"`
			Reasoning       struct {
				SupportedEfforts   []string `json:"supportedEfforts"`
				Effort             string   `json:"effort"`
				DefaultEffort      string   `json:"defaultEffort"`
				CanDisableThinking *bool    `json:"canDisableThinking"`
			} `json:"reasoning"`
		} `json:"models"`
	}
	if err := json.Unmarshal(env.Data, &cfg); err != nil {
		return nil, err
	}
	details := map[string]int{}
	for i, d := range cfg.Models {
		details[d.ID] = i
	}
	var out []Model
	for _, agent := range cfg.Agents {
		if agent.Name != "cli" {
			continue
		}
		for _, id := range agent.Models {
			if strings.HasPrefix(strings.ToLower(id), "claude-") {
				continue
			}
			m := Model{ID: id, Name: id, Vision: true}
			if at, ok := details[id]; ok {
				d := cfg.Models[at]
				if d.Name != "" {
					m.Name = d.Name
				}
				m.ContextWindow = d.MaxInputTokens
				m.Vision = d.SupportsImages
				efforts := d.Reasoning.SupportedEfforts
				if len(efforts) == 0 && !d.OnlyReasoning {
					efforts = nil
				}
				if len(efforts) > 0 {
					m.Reasoning = true
					off := !d.OnlyReasoning && (d.Reasoning.CanDisableThinking == nil || *d.Reasoning.CanDisableThinking)
					if off {
						m.Efforts = append([]string{"none"}, efforts...)
					} else {
						m.Efforts = append([]string(nil), efforts...)
					}
					def := d.Reasoning.DefaultEffort
					if def == "" {
						def = d.Reasoning.Effort
					}
					for _, e := range efforts {
						if e == def {
							m.DefaultEffort = def
							break
						}
					}
				}
			}
			out = append(out, m)
		}
	}
	tellApartAlike(out)
	return out, nil
}

// tellApartAlike names models the config lists alike by the rest of their id.
func tellApartAlike(out []Model) {
	alike := map[string][]int{}
	for i, m := range out {
		alike[m.Name] = append(alike[m.Name], i)
	}
	for name, idxs := range alike {
		if len(idxs) < 2 {
			continue
		}
		base := idxs[0]
		for _, i := range idxs {
			ok := true
			for _, j := range idxs {
				if j == i {
					continue
				}
				if !strings.HasPrefix(out[j].ID, out[i].ID+"-") {
					ok = false
					break
				}
			}
			if ok {
				base = i
				break
			}
		}
		for _, i := range idxs {
			if i == base {
				continue
			}
			rest := ""
			if strings.HasPrefix(out[i].ID, out[base].ID+"-") {
				rest = strings.ToUpper(out[i].ID[len(out[base].ID)+1:])
			}
			if rest == "" {
				rest = out[i].ID
			}
			out[i].Name = name + " (" + rest + ")"
		}
	}
}

// ---- usage ----------------------------------------------------------------------

// meterAsked calls the billing API, which sits without the /v2 prefix.
func (c *client) meterAsked(ctx context.Context, creds Credentials, path string, body map[string]any) (*http.Response, error) {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Accept", "application/json")
	h.Set("User-Agent", "WorkBuddy/"+siteApp)
	h.Set("Authorization", "Bearer "+creds.Access)
	h.Set("X-User-Id", creds.UID)
	h.Set("X-Domain", creds.domain())
	h.Set("X-Product", "SaaS")
	h.Set("X-IDE-Type", "WorkBuddy")
	for k, v := range creds.enterpriseHeaders() {
		h.Set(k, v)
	}
	timeout, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := c.send(timeout, http.MethodPost, c.baseURL+path, h, raw)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// meter decodes a billing reply; errors carry the HTTP status and whether the
// access token itself was refused.
func (c *client) meter(ctx context.Context, creds Credentials, path string, body map[string]any) (map[string]any, error) {
	if body == nil {
		body = map[string]any{}
	}
	res, err := c.meterAsked(ctx, creds, path, body)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	env, _ := parseEnvelope(raw)
	code := envCode(env)
	said := &Error{Status: res.StatusCode, Code: code}
	if res.StatusCode == http.StatusUnauthorized {
		said.InvalidToken = strings.Contains(strings.ToLower(res.Header.Get("WWW-Authenticate")), "invalid_token")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		if env.Msg != "" {
			said.Message = env.Msg
		} else if code != 0 {
			said.Message = fmt.Sprintf("error %d", code)
		} else {
			said.Message = statusText(res.StatusCode)
		}
		return nil, said
	}
	if code != 0 {
		said.Message = env.Msg
		if said.Message == "" {
			said.Message = fmt.Sprintf("error %d", code)
		}
		return nil, said
	}
	var data map[string]any
	if len(env.Data) > 0 && string(env.Data) != "null" {
		_ = json.Unmarshal(env.Data, &data)
	}
	if data == nil {
		data = map[string]any{}
	}
	return data, nil
}

// num reads a billing capacity that is a string ("438.88") or a number.
func num(v any) float64 {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	}
	return 0
}

func hasCapacity(v any) bool {
	if v == nil {
		return false
	}
	if s, ok := v.(string); ok && s == "" {
		return false
	}
	return true
}

func isPlanCode(code string) bool {
	switch code {
	case "TCACA_code_002_AkiJS3ZHF5", "TCACA_code_005_maRGyrHhw1", "TCACA_code_003_FAnt7lcmRT", "TCACA_code_023_4xbGhMrE6q", "TCACA_code_026_BaESVICNoi", "TCACA_code_027_0FCGVA6vSa", "TCACA_code_009_0XmEQc2xOf", "TCACA_code_038_OhvqZtiPKr", "TCACA_code_036_lupO5WgNdG", "TCACA_code_008_cfWoLwvjU4":
		return true
	}
	return false
}

func paidPackageCodes() []string {
	return []string{
		"TCACA_code_002_AkiJS3ZHF5", "TCACA_code_005_maRGyrHhw1",
		"TCACA_code_003_FAnt7lcmRT", "TCACA_code_023_4xbGhMrE6q",
		"TCACA_code_026_BaESVICNoi", "TCACA_code_027_0FCGVA6vSa",
		"TCACA_code_009_0XmEQc2xOf", "TCACA_code_038_OhvqZtiPKr",
		"TCACA_code_036_lupO5WgNdG",
	}
}

func freePackageCodes() []string {
	return []string{
		"TCACA_code_001_PqouKr6QWV", "TCACA_code_008_cfWoLwvjU4",
		"TCACA_code_035_ArVxJcGDsm", "TCACA_code_006_DbXS0lrypC",
		"TCACA_code_039_KRcQj7wUat", "TCACA_code_040_mi9rCYg46x",
		"TCACA_code_007_nzdH5h4Nl0", "TCACA_code_028_NtpWi0jzXs",
		"TCACA_code_037_WxOD3MpI2o", "TCACA_code_029_6wCGEWquYy",
		"TCACA_code_030_BjSt89qTvr",
	}
}

const dailyCode = "TCACA_code_001_PqouKr6QWV"

type creditKind struct{ total, used float64 }

func creditWindow(name string, used, total float64) UsageWindow {
	w := UsageWindow{
		Name: name, Unit: stringPtr("credits"),
	}
	if total > 0 {
		pct := 100 * used / total
		w.Used = floatPtr(pct)
		w.Amount = floatPtr(used)
		w.Limit = floatPtr(total)
		w.Display = stringPtr(compactJSON(used) + " / " + compactJSON(total))
	}
	return w
}

func compactJSON(f float64) string {
	if f == float64(int64(f)) {
		return strconv.FormatInt(int64(f), 10)
	}
	s := strconv.FormatFloat(f, 'f', 2, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

// usageOf turns a resource summary into the credit cards.
func usageOf(sum map[string]any, plan string) Usage {
	out := Usage{Windows: nil}
	if plan == "" {
		if paid, _ := sum["IsPaidUser"].(bool); paid {
			plan = "Pro"
		} else {
			plan = "Free plan"
		}
	}
	out.Plan = stringPtr(plan)
	var mine, extra creditKind
	var left float64
	var bags int
	groups, _ := sum["CreditGroups"].([]any)
	hasGroup := false
	for _, raw := range groups {
		g, ok := raw.(map[string]any)
		if !ok || !hasCapacity(g["CycleTotalCapacity"]) {
			continue
		}
		hasGroup = true
		kind := &extra
		if g["Kind"] == "plan_base" {
			kind = &mine
		}
		kind.total += num(g["CycleTotalCapacity"])
		kind.used += num(g["CycleUsedCapacity"])
	}
	packages, _ := sum["Packages"].([]any)
	sub, _ := sum["SubscriptionPackageCode"].(string)
	for _, raw := range packages {
		p, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		code, _ := p["PackageCode"].(string)
		if hasCapacity(p["CycleTotalCapacity"]) {
			if hasGroup {
				continue
			}
			kind := &extra
			if code == sub || isPlanCode(code) {
				kind = &mine
			}
			kind.total += num(p["CycleTotalCapacity"])
			kind.used += num(p["CycleUsedCapacity"])
		} else if hasCapacity(p["CycleRemainCapacity"]) {
			left += num(p["CycleRemainCapacity"])
			bags++
		}
	}
	switch {
	case mine.total > 0 && extra.total > 0:
		credits := creditWindow("Credits", mine.used, mine.total)
		more := creditWindow("Extra credits", extra.used, extra.total)
		total := creditWindow("Total credits", mine.used+extra.used, mine.total+extra.total)
		credits.Aside, more.Aside = true, true
		out.Windows = append(out.Windows, credits, more, total)
	case mine.total+extra.total > 0:
		out.Windows = append(out.Windows, creditWindow("Credits", mine.used+extra.used, mine.total+extra.total))
	}
	if bags > 0 && (mine.total+extra.total == 0 || left > 0) {
		out.Windows = append(out.Windows, UsageWindow{
			Name: "Prepaid credits", Balance: floatPtr(left),
			Display: stringPtr(compactJSON(left) + " credits"), Unit: stringPtr("credits"),
		})
	}
	return out
}

// packageRow is one package in the package lists.
type packageRow struct {
	PackageCode                string
	CapacityType               string
	CycleTotalCapacity         any
	CycleUsedCapacity          any
	CycleStartTime             string
	CycleEndTime               string
	DeductionEndTime           any
	ExpiredTime                any
	CycleCapacityRemain        any
	CycleCapacityRemainPrecise any
}

func rowString(v any) string {
	s, _ := v.(string)
	return s
}

func parseBeijing(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	layouts := []string{"2006-01-02 15:04:05", time.RFC3339}
	for _, layout := range layouts {
		var t time.Time
		var err error
		if layout == "2006-01-02 15:04:05" {
			t, err = time.ParseInLocation(layout, s, time.FixedZone("CST", 8*3600))
		} else {
			t, err = time.Parse(layout, s)
		}
		if err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func endOfPackage(p packageRow) int64 {
	if n := int64(num(p.DeductionEndTime)); n > 0 {
		return n
	}
	for _, v := range []any{p.ExpiredTime, p.CycleEndTime} {
		if t := parseBeijing(rowString(v)); t > 0 {
			return t
		}
	}
	return 0
}

// packagesOf lists every package with credits, as WorkBuddy's client asks.
func (c *client) packagesOf(ctx context.Context, creds Credentials, now int64) []packageRow {
	day := time.UnixMilli(now + 8*3600*1000).UTC().Format("2006-01-02")
	type query struct {
		path string
		body map[string]any
	}
	queries := []query{
		{"/billing/meter/get-user-resource-paid-packages", map[string]any{"PackageCodes": paidPackageCodes(), "NeedRenewInfo": true}},
		{"/billing/meter/get-user-resource-free-packages", map[string]any{
			"PackageCodes":         freePackageCodes(),
			"SlicePeriodStartTime": day + " 00:00:00",
			"SlicePeriodEndTime":   day + " 23:59:59",
		}},
	}
	var out []packageRow
	for _, q := range queries {
		for page := 1; page <= 10; page++ {
			body := map[string]any{"PageNumber": page, "PageSize": 200, "Status": []int{0, 3}}
			for k, v := range q.body {
				body[k] = v
			}
			data, err := c.meter(ctx, creds, q.path, body)
			if err != nil {
				break
			}
			rows, _ := data["Accounts"].([]any)
			for _, raw := range rows {
				if m, ok := raw.(map[string]any); ok {
					out = append(out, packageFromMap(m))
				}
			}
			if len(rows) < 200 || len(out) >= int(num(data["TotalCount"])) {
				break
			}
		}
	}
	return out
}

func packageFromMap(m map[string]any) packageRow {
	p := packageRow{
		PackageCode:                rowString(m["PackageCode"]),
		CapacityType:               rowString(m["CapacityType"]),
		CycleTotalCapacity:         m["CycleTotalCapacity"],
		CycleUsedCapacity:          m["CycleUsedCapacity"],
		CycleStartTime:             rowString(m["CycleStartTime"]),
		CycleEndTime:               rowString(m["CycleEndTime"]),
		DeductionEndTime:           m["DeductionEndTime"],
		ExpiredTime:                m["ExpiredTime"],
		CycleCapacityRemain:        m["CycleCapacityRemain"],
		CycleCapacityRemainPrecise: m["CycleCapacityRemainPrecise"],
	}
	return p
}

func isoMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339Nano)
}

// runsOutOf is when the soonest credits left are lost and how many.
func runsOutOf(sum map[string]any, packages []packageRow, now int64, only func(string) bool) (int64, float64, bool) {
	counted := map[string]bool{}
	if rows, ok := sum["Packages"].([]any); ok {
		for _, raw := range rows {
			if m, ok := raw.(map[string]any); ok {
				counted[rowString(m["PackageCode"])] = true
			}
		}
	}
	var at int64
	var amount float64
	for _, p := range packages {
		if !counted[p.PackageCode] || !only(p.PackageCode) ||
			p.PackageCode == dailyCode || p.CapacityType == "4" {
			continue
		}
		left := num(p.CycleCapacityRemainPrecise)
		if left == 0 {
			left = num(p.CycleCapacityRemain)
		}
		end := endOfPackage(p)
		if left <= 0 || end <= now {
			continue
		}
		if at == 0 || end < at {
			at = end
			amount = left
		} else if end == at {
			amount += left
		}
	}
	return at, amount, at > 0
}

// cycleOf is when the plan's credits start again.
func cycleOf(sum map[string]any, packages []packageRow, now int64) (int64, float64, bool) {
	sub := rowString(sum["SubscriptionPackageCode"])
	of := func(p packageRow) (int64, float64, bool) {
		end := parseBeijing(p.CycleEndTime)
		start := parseBeijing(p.CycleStartTime)
		if end <= now {
			return 0, 0, false
		}
		span := float64(0)
		if start > 0 && start < end {
			span = float64(end-start) / 1000
		}
		return end, span, true
	}
	if sub != "" {
		for _, p := range packages {
			if p.PackageCode == sub {
				return of(p)
			}
		}
		return 0, 0, false
	}
	for _, p := range packages {
		if p.CapacityType == "4" {
			return of(p)
		}
	}
	return 0, 0, false
}

// enrichUsage adds the plan's reset and the soonest lapsing credits.
func (c *client) enrichUsage(ctx context.Context, creds Credentials, out *Usage, sum map[string]any) {
	var credits, extra, total *UsageWindow
	for i := range out.Windows {
		switch out.Windows[i].Name {
		case "Credits":
			credits = &out.Windows[i]
		case "Extra credits":
			extra = &out.Windows[i]
		case "Total credits":
			total = &out.Windows[i]
		}
	}
	if credits == nil {
		return
	}
	now := nowMillis()
	packages := c.packagesOf(ctx, creds, now)
	if end, span, ok := cycleOf(sum, packages, now); ok {
		credits.ResetsAt = stringPtr(isoMillis(end))
		if span > 0 {
			credits.Span = floatPtr(span)
		}
	}
	if extra != nil && total != nil {
		ofPlan := func(code string) bool {
			return code == rowString(sum["SubscriptionPackageCode"]) || isPlanCode(code)
		}
		if at, amount, ok := runsOutOf(sum, packages, now, ofPlan); ok {
			credits.RunsOutAt, credits.RunsOut = stringPtr(isoMillis(at)), floatPtr(amount)
		}
		if at, amount, ok := runsOutOf(sum, packages, now, func(code string) bool { return !ofPlan(code) }); ok {
			extra.RunsOutAt, extra.RunsOut = stringPtr(isoMillis(at)), floatPtr(amount)
		}
		refreshed := creditWindow("Total credits", *credits.Amount+*extra.Amount, *credits.Limit+*extra.Limit)
		refreshed.Aside = true
		refreshed.ResetsAt, refreshed.Span = credits.ResetsAt, credits.Span
		soon := credits
		if extra.RunsOutAt != nil && (credits.RunsOutAt == nil ||
			parseBeijing(*extra.RunsOutAt) < parseBeijing(*credits.RunsOutAt)) {
			soon = extra
		}
		refreshed.RunsOutAt = soon.RunsOutAt
		if soon.RunsOut != nil {
			sumOut := *soon.RunsOut
			if soon == credits && credits.RunsOutAt != nil && extra.RunsOutAt != nil &&
				*credits.RunsOutAt == *extra.RunsOutAt && extra.RunsOut != nil {
				sumOut += *extra.RunsOut
			}
			refreshed.RunsOut = floatPtr(sumOut)
		}
		*total = refreshed
	} else if at, amount, ok := runsOutOf(sum, packages, now, func(string) bool { return true }); ok {
		credits.RunsOutAt, credits.RunsOut = stringPtr(isoMillis(at)), floatPtr(amount)
	}
}

// enterpriseUsageOf reads an enterprise account's flat credit meter.
func enterpriseUsageOf(u map[string]any) *UsageWindow {
	limit := num(u["limitNum"])
	if limit <= 0 {
		return nil
	}
	w := creditWindow("Credits", num(u["credit"]), limit)
	if reset := parseBeijing(rowString(u["cycleResetTime"])); reset > 0 {
		w.ResetsAt = stringPtr(isoMillis(reset))
		if start := parseBeijing(rowString(u["cycleStartTime"])); start > 0 && start < reset {
			w.Span = floatPtr(float64(reset-start) / 1000)
		}
	}
	return &w
}

// Usage reads an account's card, renewing the token once if the billing API
// refuses it. signIn is kept, expired or renewed, as the card reports it.
func (c *client) Usage(ctx context.Context, creds Credentials, save func(Credentials)) (Usage, error) {
	if creds.Type == AuthAPI {
		return Usage{
			Windows: nil,
			Error:   stringPtr("API Key 账号不提供积分读数；请在 " + siteKeysURL + " 查看"),
			SignIn:  stringPtr("kept"),
		}, nil
	}
	fresh, err := c.fresh(ctx, creds, save)
	if err != nil {
		return Usage{Windows: nil, Error: stringPtr(err.Error()), SignIn: stringPtr("kept")}, nil
	}
	creds = fresh
	said := "kept"
	sum, err := c.meter(ctx, creds, "/billing/meter/get-user-resource-summary", nil)
	if err != nil {
		var wb *Error
		if !errors.As(err, &wb) || wb.Status != http.StatusUnauthorized {
			return Usage{Windows: nil, Error: stringPtr(err.Error()), SignIn: stringPtr("kept")}, nil
		}
		next, refreshErr := c.refresh(ctx, creds)
		if refreshErr != nil {
			signIn := "kept"
			if errors.As(refreshErr, &wb) && wb.Bare {
				signIn = "expired"
			}
			return Usage{Windows: nil, Error: stringPtr("WorkBuddy 拒绝了这次登录，请重新登录"), SignIn: stringPtr(signIn)}, nil
		}
		creds = next
		if save != nil {
			save(creds)
		}
		sum, err = c.meter(ctx, creds, "/billing/meter/get-user-resource-summary", nil)
		if err != nil {
			signIn := "kept"
			if errors.As(err, &wb) && wb.InvalidToken {
				signIn = "expired"
			}
			return Usage{Windows: nil, Error: stringPtr(err.Error()), SignIn: stringPtr(signIn)}, nil
		}
		said = "renewed"
	}
	out := usageOf(sum, "")
	if len(out.Windows) == 0 {
		if ent, err := c.meter(ctx, creds, "/billing/meter/get-enterprise-user-usage", nil); err == nil {
			if w := enterpriseUsageOf(ent); w != nil {
				out.Plan = stringPtr("Enterprise")
				out.Windows = []UsageWindow{*w}
			}
		}
	}
	c.enrichUsage(ctx, creds, &out, sum)
	out.SignIn = stringPtr(said)
	return out, nil
}

// checkinStatus is the event as an account sees it.
type checkinStatus struct {
	Active         bool    `json:"active"`
	TodayCheckedIn bool    `json:"today_checked_in"`
	StreakDays     float64 `json:"streak_days"`
	DailyCredit    float64 `json:"daily_credit"`
	TodayCredit    float64 `json:"today_credit"`
}

// Checkin claims the account's daily credits. Transient failures retry twice.
func (c *client) Checkin(ctx context.Context, creds Credentials, save func(Credentials)) (Checkin, error) {
	if creds.Type == AuthAPI {
		return Checkin{Outcome: CheckinIneligible, Message: "API Key 账号不参与签到"}, nil
	}
	fresh, err := c.fresh(ctx, creds, save)
	if err != nil {
		return Checkin{}, err
	}
	creds = fresh
	var status checkinStatus
	var stErr error
	for attempt := 0; ; attempt++ {
		stErr = c.meterInto(ctx, creds, "/v2/billing/meter/checkin-activity-status", &status)
		if stErr == nil {
			break
		}
		if !isOffline(stErr) || attempt >= 2 {
			break
		}
		if !sleepCtx(ctx, time.Duration(2000*(attempt+1))*time.Millisecond) {
			return Checkin{}, ctx.Err()
		}
	}
	if stErr != nil {
		var wb *Error
		if errors.As(stErr, &wb) && wb.Code == 1001 {
			return Checkin{Outcome: CheckinDone}, nil
		}
		if errors.As(stErr, &wb) && wb.Status > 0 {
			return Checkin{Outcome: CheckinFailed, Message: wb.Message}, nil
		}
		return Checkin{}, stErr
	}
	if !status.Active {
		return Checkin{Outcome: CheckinInactive}, nil
	}
	if status.TodayCheckedIn {
		out := Checkin{Outcome: CheckinDone}
		if status.TodayCredit > 0 {
			out.Credit = floatPtr(status.TodayCredit)
		} else if status.DailyCredit > 0 {
			out.Credit = floatPtr(status.DailyCredit)
		}
		if status.StreakDays > 0 {
			n := int(status.StreakDays)
			out.Streak = &n
		}
		return out, nil
	}
	for attempt := 0; ; attempt++ {
		var got struct {
			Credit     float64 `json:"credit"`
			StreakDays float64 `json:"streak_days"`
			Message    string  `json:"message"`
		}
		err := c.meterInto(ctx, creds, "/v2/billing/meter/daily-checkin", &got)
		if err == nil {
			out := Checkin{Outcome: CheckinClaimed, Message: got.Message}
			if got.Credit > 0 {
				out.Credit = floatPtr(got.Credit)
			}
			if got.StreakDays > 0 {
				n := int(got.StreakDays)
				out.Streak = &n
			}
			return out, nil
		}
		var wb *Error
		if errors.As(err, &wb) {
			switch wb.Code {
			case 1001:
				return Checkin{Outcome: CheckinDone}, nil
			case 1002:
				return Checkin{Outcome: CheckinIneligible, Message: wb.Message}, nil
			case 1003:
				return Checkin{Outcome: CheckinInactive, Message: wb.Message}, nil
			}
			if wb.Status == http.StatusUnauthorized {
				if _, probeErr := c.meter(ctx, creds, "/billing/meter/get-user-resource-summary", nil); probeErr == nil {
					return Checkin{Outcome: CheckinIneligible, Message: "WorkBuddy 的签到只在它自己的应用里可用"}, nil
				}
				return Checkin{}, err
			}
			transient := wb.Status >= 500 || wb.Code == 10000 || isOffline(err)
			if transient && attempt < 2 {
				if !sleepCtx(ctx, time.Duration(2000*(attempt+1))*time.Millisecond) {
					return Checkin{}, ctx.Err()
				}
				continue
			}
			if wb.Status > 0 {
				return Checkin{Outcome: CheckinFailed, Message: wb.Message}, nil
			}
		}
		return Checkin{}, err
	}
}

func (c *client) meterInto(ctx context.Context, creds Credentials, path string, dst any) error {
	res, err := c.meterAsked(ctx, creds, path, map[string]any{})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	env, _ := parseEnvelope(raw)
	code := envCode(env)
	errObj := &Error{Status: res.StatusCode, Code: code, Message: env.Msg}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		if errObj.Message == "" {
			errObj.Message = statusText(res.StatusCode)
		}
		return errObj
	}
	if code != 0 {
		if errObj.Message == "" {
			errObj.Message = fmt.Sprintf("error %d", code)
		}
		return errObj
	}
	if dst != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		return json.Unmarshal(env.Data, dst)
	}
	return nil
}

func isOffline(err error) bool {
	if err == nil {
		return false
	}
	var wb *Error
	if errors.As(err, &wb) {
		return false
	}
	return true
}

// hashID is the 32 hex digits WorkBuddy's client derives an id from.
func hashID(salt, kind string, pieces []string) string {
	h := sha256.New()
	h.Write([]byte(salt + "|" + kind + "|"))
	for _, p := range pieces {
		h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}
