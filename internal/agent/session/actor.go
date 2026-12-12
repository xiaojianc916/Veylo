package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/core"
	agentstore "veylo/internal/agent/store"
	"veylo/internal/kit/clock"
	"veylo/internal/kit/errs"
)

type Runner interface {
	RunTurn(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error)
}

type TurnInput struct {
	Text      string
	Model     string
	Mode      string
	Workspace string
	Turn      core.TurnID
}

type TurnResult struct {
	Status string
	Reason string
	Code   string
	Usage  core.TokenUsage
	Model  string
}

type ActorDeps struct {
	Log       agentstore.EventLog
	Snapshots agentstore.SnapshotStore
	Drafts    agentstore.DraftStore
	Clock     clock.Clock
	Runner    Runner
	Rewinder  Rewinder
	// OnClose runs once when the actor closes, for SessionEnd hooks. It is
	// called after the turn goroutine has stopped, so it cannot race a tool.
	OnClose       func(ctx context.Context)
	PromptSubmit  func(ctx context.Context, session core.SessionID, turn core.TurnID, text string) (added, deny string)
	IdleTimeout   time.Duration
	Model         string
	Toolset       string
	ToolMap       func() (digest string, tools map[string]string)
	BranchSummary func(ctx context.Context, abandoned []core.Message) (string, core.TokenUsage, error)
}

type RestorePlan struct {
	Turn         core.TurnID
	Exact        []RestoreFile
	Snapshot     string
	Degraded     bool
	Conflicts    []RestoreConflict
	Irreversible []string
}

type RestoreFile struct {
	Path    string
	Existed bool
	Hash    string
}

type RestoreConflict struct {
	Path        string
	CurrentHash string
	PostHash    string
}

type RestoreResult struct {
	Restored []string
	Skipped  []string
}

type Rewinder interface {
	PlanRestore(ctx context.Context, turn core.TurnID) (RestorePlan, error)
	Restore(ctx context.Context, turn core.TurnID, keep map[string]bool) (RestoreResult, error)
}

type Actor struct {
	id   core.SessionID
	deps ActorDeps

	mu     sync.Mutex
	seq    uint64
	ring   []core.SessionEvent
	proj   *projState
	live   *LiveState
	closed bool

	subs map[*Subscription]struct{}

	running   bool
	cancel    context.CancelFunc
	steers    []string
	followUps []string
	pending   map[core.InteractionID]chan core.Response

	idleTimer   *time.Timer
	lastToolset string
	broken      error
	leaf        uint64
	applied     uint64
	waiting     map[uint64][]core.SessionEvent
	snapAt      uint64

	wg sync.WaitGroup
}

const RingSize = 2048

type LiveState struct {
	Version   uint64
	Step      int
	Phase     core.TurnPhase
	Text      string
	Reasoning string
	Calls     map[core.CallID]string
	Progress  map[core.CallID]string
}

func (l *LiveState) clone() *LiveState {
	if l == nil {
		return nil
	}
	out := *l
	out.Calls = map[core.CallID]string{}
	for k, v := range l.Calls {
		out.Calls[k] = v
	}
	out.Progress = map[core.CallID]string{}
	for k, v := range l.Progress {
		out.Progress[k] = v
	}
	return &out
}

func NewActor(ctx context.Context, deps ActorDeps, id core.SessionID) (*Actor, error) {
	if deps.Log == nil {
		return nil, errs.Newf(errs.ErrInvalid, "session actor needs an event log")
	}
	if deps.Clock == nil {
		deps.Clock = clock.Real{}
	}
	a := &Actor{
		id: id, deps: deps, proj: newProjState(), lastToolset: deps.Toolset,
		subs:    map[*Subscription]struct{}{},
		pending: map[core.InteractionID]chan core.Response{},
		waiting: map[uint64][]core.SessionEvent{},
	}
	if err := a.load(ctx); err != nil {
		return nil, err
	}
	if err := a.recover(ctx); err != nil {
		return nil, err
	}
	a.armIdle()
	return a, nil
}

func (a *Actor) load(ctx context.Context) error {
	var from uint64
	haveSnapshot := false
	if a.deps.Snapshots != nil {
		snap, err := a.deps.Snapshots.Load(ctx, a.id, ProjectionVersion)
		if err == nil {
			if p, ok := importProjection(snap.Data); ok && p.leaf == snap.Seq {
				a.proj = p
				from = snap.Seq
				a.seq = snap.Seq
				haveSnapshot = true
			}
		}
	}
	events, err := a.deps.Log.Read(ctx, a.id, from, 0)
	if err != nil {
		return err
	}
	if haveSnapshot {
		a.snapAt = from
	}
	if haveSnapshot && !hasBranchMove(events) {
		for _, e := range events {
			a.apply(e)
		}
		a.applied = a.seq
		return nil
	}
	all := events
	if haveSnapshot {
		all, err = a.deps.Log.Read(ctx, a.id, 0, 0)
		if err != nil {
			return err
		}
	}
	head := uint64(0)
	if n := len(all); n > 0 {
		head = all[n-1].Seq
	}
	if hasBranchMove(all) {
		for _, e := range pathTo(all, leafOf(all, 0)) {
			a.apply(e)
		}
	} else {
		for _, e := range all {
			a.apply(e)
		}
	}
	if head > a.seq {
		a.seq = head
	}
	a.leaf = a.proj.leaf
	a.applied = a.seq
	return nil
}

func (a *Actor) apply(e core.SessionEvent) {
	if e.Seq > a.seq {
		a.seq = e.Seq
	}
	if len(a.ring) >= RingSize {
		a.ring = a.ring[len(a.ring)-RingSize+1:]
	}
	a.ring = append(a.ring, e)
	a.proj.reduce(e)
}

func (a *Actor) ID() core.SessionID { return a.id }

func (a *Actor) Seq() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.seq
}

func (a *Actor) Recent(limit int) []core.SessionEvent {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := len(a.ring)
	if limit > 0 && n > limit {
		n = limit
	}
	out := make([]core.SessionEvent, n)
	copy(out, a.ring[len(a.ring)-n:])
	return out
}

func (a *Actor) Append(ctx context.Context, events ...core.SessionEvent) error {
	if len(events) == 0 {
		return nil
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return errs.ErrClosed
	}
	if a.broken != nil {
		err := a.broken
		a.mu.Unlock()
		return err
	}
	now := a.deps.Clock.Now()
	parent := a.leaf
	for i := range events {
		events[i].Session = a.id
		events[i].Seq = a.seq + uint64(i) + 1
		events[i].Parent = parent
		parent = events[i].Seq
		events[i].At = now
	}
	a.leaf = parent
	// Reserve the range before releasing the lock. Tool calls finish in parallel
	// and each appends its own event, so a sequence handed out after the write
	// would be handed out twice.
	first := a.seq + 1
	a.seq += uint64(len(events))
	a.mu.Unlock()

	if err := a.deps.Log.Append(ctx, a.id, events); err != nil {
		a.mu.Lock()
		a.broken = err
		a.mu.Unlock()
		return err
	}

	a.mu.Lock()
	// Apply in sequence order. A parallel call can finish before an earlier one,
	// so its entries wait until the gap closes; the projection then always sees
	// one contiguous prefix and a snapshot never claims an entry it skipped.
	a.waiting[first] = events
	for {
		next, ok := a.waiting[a.applied+1]
		if !ok {
			break
		}
		delete(a.waiting, a.applied+1)
		for _, e := range next {
			a.apply(e)
		}
		a.applied += uint64(len(next))
	}
	shouldSnapshot := a.deps.Snapshots != nil && a.applied-a.snapAt >= 500
	var data []byte
	var snapSeq uint64
	if shouldSnapshot {
		data = exportProjection(a.proj)
		snapSeq, a.snapAt = a.applied, a.applied
	}
	a.mu.Unlock()
	if shouldSnapshot {
		_ = a.deps.Snapshots.Save(ctx, agentstore.Snapshot{
			Session: a.id, Seq: snapSeq, ProjVersion: ProjectionVersion, Data: data,
		})
	}
	a.wake()
	return nil
}

func (a *Actor) wake() {
	a.mu.Lock()
	subs := make([]*Subscription, 0, len(a.subs))
	for sub := range a.subs {
		subs = append(subs, sub)
	}
	a.mu.Unlock()
	for _, sub := range subs {
		sub.signal()
	}
}

func (a *Actor) Snapshot() Projection {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.proj.snapshot()
}

func (a *Actor) UpdateLive(fn func(*LiveState)) {
	a.mu.Lock()
	if a.live == nil {
		a.live = &LiveState{Calls: map[core.CallID]string{}, Progress: map[core.CallID]string{}}
	}
	fn(a.live)
	a.live.Version++
	a.mu.Unlock()
	a.wake()
}

func (a *Actor) Live() *LiveState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.live.clone()
}

func (a *Actor) Submit(ctx context.Context, in TurnInput) error {
	a.mu.Lock()
	if a.running {
		a.followUps = append(a.followUps, in.Text)
		a.mu.Unlock()
		return nil
	}
	a.mu.Unlock()
	return a.startTurn(ctx, in)
}

func (a *Actor) startTurn(ctx context.Context, in TurnInput) error {
	model, mode := a.modelAndMode()
	if model == "" {
		model = a.deps.Model
	}
	if in.Model != "" {
		model = in.Model
	}
	if in.Mode != "" {
		mode = in.Mode
	}
	// Passing only the caller's input would ignore a model or mode set on the
	// session, and turn.started would describe a model the request never used.
	in.Model = model
	in.Mode = mode
	digest := a.deps.Toolset
	var tools map[string]string
	if a.deps.ToolMap != nil {
		if current, mapping := a.deps.ToolMap(); current != "" {
			digest = current
			a.mu.Lock()
			if current != a.lastToolset {
				tools = mapping
				a.lastToolset = current
			}
			a.mu.Unlock()
		}
	}
	turn := core.NewTurnID()
	if a.deps.PromptSubmit != nil {
		added, deny := a.deps.PromptSubmit(ctx, a.id, turn, in.Text)
		if deny != "" {
			return errs.Newf(errs.ErrDenied, "prompt rejected by a hook: %s", deny)
		}
		if added != "" {
			in.Text += "\n\n" + added
		}
	}
	msg := core.Message{
		ID: string(core.NewCallID()), Role: core.RoleUser,
		Parts:     []core.Part{{Kind: core.PartText, Text: in.Text}},
		CreatedAt: a.deps.Clock.Now(),
	}
	if err := a.Append(ctx,
		core.SessionEvent{Type: core.TypeMessageUser, Turn: turn, Payload: must(core.MessageData{Message: msg})},
		core.SessionEvent{Type: core.TypeTurnStarted, Turn: turn, Payload: must(core.TurnStartedData{
			Model: model, Mode: mode, Toolset: digest, Tools: tools,
		})},
	); err != nil {
		return err
	}

	in.Turn = turn
	runCtx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.running = true
	a.cancel = cancel
	a.live = nil
	a.mu.Unlock()

	a.wg.Add(1)
	go a.runTurn(runCtx, turn, in)
	return nil
}

func (a *Actor) runTurn(ctx context.Context, turn core.TurnID, in TurnInput) {
	defer a.wg.Done()
	defer func() {
		a.mu.Lock()
		if !a.running || a.cancel == nil {
			a.mu.Unlock()
			return
		}
		a.running = false
		a.cancel = nil
		a.live = nil
		var next string
		if len(a.followUps) > 0 {
			next = a.followUps[0]
			a.followUps = a.followUps[1:]
		}
		a.mu.Unlock()
		if next != "" {
			_ = a.startTurn(context.Background(), TurnInput{Text: next})
		}
		a.armIdle()
	}()

	res := TurnResult{Status: "completed"}
	if a.deps.Runner == nil {
		res = TurnResult{Status: "failed", Reason: "no runner configured"}
	} else {
		out, err := a.deps.Runner.RunTurn(ctx, a, in)
		res = out
		if err != nil {
			res.Status = "failed"
			res.Reason = err.Error()
		}
		if errors.Is(ctx.Err(), context.Canceled) && res.Status == "" {
			res.Status = "cancelled"
		}
	}
	if res.Status == "" {
		res.Status = "completed"
	}
	payload := core.TurnEndedData{
		Status: res.Status, Reason: res.Reason, Code: res.Code,
		Usage: res.Usage, Model: res.Model,
	}
	_ = a.Append(context.Background(), core.SessionEvent{Type: core.TypeTurnEnded, Turn: turn, Payload: must(payload)})
}

func (a *Actor) modelAndMode() (string, string) {
	snap := a.Snapshot()
	return snap.Model, snap.Mode
}

func (a *Actor) Compact(ctx context.Context) error {
	if a.Snapshot().Running {
		return errs.Newf(errs.ErrConflict, "cannot compact while a turn is running")
	}
	compactor, ok := a.deps.Runner.(interface {
		Compact(context.Context, *Actor) error
	})
	if !ok {
		return errs.Newf(errs.ErrUnsupported, "this runner cannot compact")
	}
	return compactor.Compact(ctx, a)
}

func (a *Actor) Steer(_ context.Context, text string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.steers = append(a.steers, text)
	return nil
}

func (a *Actor) DrainSteer() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := append([]string(nil), a.steers...)
	a.steers = nil
	return out
}

func (a *Actor) Cancel(reason string) {
	a.mu.Lock()
	cancel := a.cancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *Actor) SetModel(ctx context.Context, model string) error {
	return a.Append(ctx, core.SessionEvent{Type: core.TypeSessionModel, Payload: must(core.ModelSetData{Model: model})})
}

func (a *Actor) SetMode(ctx context.Context, mode string) error {
	return a.Append(ctx, core.SessionEvent{Type: core.TypeSessionMode, Payload: must(core.ModeSetData{Mode: mode})})
}

func (a *Actor) PlanRestore(ctx context.Context, turn core.TurnID) (RestorePlan, error) {
	if a.deps.Rewinder == nil {
		return RestorePlan{}, errs.Newf(errs.ErrUnsupported, "session has no change tracker")
	}
	return a.deps.Rewinder.PlanRestore(ctx, turn)
}

func (a *Actor) Rewind(ctx context.Context, turn core.TurnID, keep map[string]bool) (RestoreResult, error) {
	if a.deps.Rewinder == nil {
		return RestoreResult{}, errs.Newf(errs.ErrUnsupported, "session has no change tracker")
	}
	res, err := a.deps.Rewinder.Restore(ctx, turn, keep)
	if err != nil {
		return res, err
	}
	if err := a.Append(ctx, core.SessionEvent{
		Type: core.TypeChangeRestored, Turn: turn,
		Payload: must(core.ChangeRestoredData{Turn: turn}),
	}); err != nil {
		return res, err
	}
	return res, nil
}

func (a *Actor) Respond(ctx context.Context, id core.InteractionID, resp core.Response) error {
	a.mu.Lock()
	ch, ok := a.pending[id]
	a.mu.Unlock()
	if ok {
		select {
		case ch <- resp:
		default:
		}
		return nil
	}
	if text := responseText(resp.Data); text != "" {
		return a.Submit(ctx, TurnInput{Text: "About your earlier question: " + text})
	}
	return errs.Newf(errs.ErrNotFound, "interaction %s", id)
}

func (a *Actor) RequestInteraction(ctx context.Context, in core.Interaction) (core.Response, error) {
	if !in.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, in.Deadline)
		defer cancel()
	}
	ch := make(chan core.Response, 1)
	a.mu.Lock()
	a.pending[in.ID] = ch
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.pending, in.ID)
		a.mu.Unlock()
	}()
	select {
	case resp := <-ch:
		return resp, nil
	case <-ctx.Done():
		return core.Response{Answered: false}, ctx.Err()
	}
}

func (a *Actor) ForkTurn(ctx context.Context, userMsg string) (*Actor, error) {
	events, err := a.deps.Log.Read(ctx, a.id, 0, 0)
	if err != nil {
		return nil, err
	}
	path := pathTo(events, leafOf(events, 0))
	var turn core.TurnID
	for _, e := range path {
		if e.Type != core.TypeMessageUser {
			continue
		}
		var data core.MessageData
		if json.Unmarshal(e.Payload, &data) == nil && string(data.Message.ID) == userMsg {
			turn = e.Turn
			break
		}
	}
	if turn == "" {
		return nil, errs.Newf(errs.ErrNotFound, "no turn starts with message %q", userMsg)
	}
	var at uint64
	for _, e := range path {
		if e.Turn == turn {
			at = e.Seq
		}
	}
	if at == 0 {
		return nil, errs.Newf(errs.ErrNotFound, "turn %s has no entries", turn)
	}
	return a.Fork(ctx, at)
}

type NavigateOptions struct {
	Reason    string
	Summarize bool
}

func (a *Actor) Navigate(ctx context.Context, to uint64, opts NavigateOptions) error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return errs.ErrClosed
	}
	if a.running {
		a.mu.Unlock()
		return errs.Newf(errs.ErrInvalid, "cannot move the branch while a turn is running")
	}
	from, head := a.proj.leaf, a.seq
	a.mu.Unlock()
	if to == 0 || to > head {
		return errs.Newf(errs.ErrInvalid, "no entry %d in this session", to)
	}
	if to == from {
		return nil
	}

	// The summary is bookkeeping for the branch that continues, not a condition
	// of the move: a summarizer that is slow, unconfigured or out of quota must
	// not make "continue from here" fail. A failure is recorded with the usage
	// event and the move goes on without it.
	var summary string
	var usage core.TokenUsage
	var summaryErr error
	if opts.Summarize && a.deps.BranchSummary != nil {
		events, err := a.deps.Log.Read(ctx, a.id, 0, 0)
		if err != nil {
			return err
		}
		summary, usage, summaryErr = a.deps.BranchSummary(ctx, abandonedMessages(events, from, to))
	}

	// Replay the target path first: the marker below commits the move, and a
	// reader that sees the marker must already see the new path.
	if err := a.rebuild(ctx, to); err != nil {
		return err
	}
	if err := a.Append(ctx, core.SessionEvent{
		Type:    core.TypeBranchMoved,
		Payload: must(core.BranchMovedData{From: from, To: to, Reason: opts.Reason}),
	}); err != nil {
		return err
	}
	if strings.TrimSpace(summary) != "" {
		if err := a.Append(ctx, core.SessionEvent{
			Type:    core.TypeBranchSummary,
			Payload: must(core.BranchSummaryData{From: from, To: to, Summary: summary}),
		}); err != nil {
			return err
		}
	}
	if usage != (core.TokenUsage{}) || summaryErr != nil {
		data := core.ModelUsageData{Purpose: "branch-summary", Usage: usage}
		if summaryErr != nil {
			data.Error = summaryErr.Error()
		}
		_ = a.Append(ctx, core.SessionEvent{Type: core.TypeModelUsage, Payload: must(data)})
	}
	return nil
}

func (a *Actor) rebuild(ctx context.Context, leaf uint64) error {
	events, err := a.deps.Log.Read(ctx, a.id, 0, 0)
	if err != nil {
		return err
	}
	head := uint64(0)
	if n := len(events); n > 0 {
		head = events[n-1].Seq
	}
	p := newProjState()
	for _, e := range pathTo(events, leaf) {
		p.reduce(e)
	}
	a.mu.Lock()
	a.proj = p
	a.leaf = leaf
	if head > a.seq {
		a.seq = head
	}
	a.mu.Unlock()
	a.wake()
	return nil
}

func (a *Actor) pathEvents(ctx context.Context) ([]core.SessionEvent, error) {
	events, err := a.deps.Log.Read(ctx, a.id, 0, 0)
	if err != nil || !hasBranchMove(events) {
		return events, err
	}
	return pathTo(events, leafOf(events, 0)), nil
}

func (a *Actor) Fork(ctx context.Context, atSeq uint64) (*Actor, error) {
	events, err := a.deps.Log.Read(ctx, a.id, 0, 0)
	if err != nil {
		return nil, err
	}
	path := pathTo(events, atSeq)
	if len(path) == 0 {
		return nil, errs.Newf(errs.ErrNotFound, "no entry %d in this session", atSeq)
	}
	newID := core.NewSessionID()
	copyEvents := make([]core.SessionEvent, 0, len(path)+1)
	for _, e := range path {
		if e.Type == core.TypeBranchMoved {
			continue
		}
		e.Session = newID
		copyEvents = append(copyEvents, e)
	}
	copyEvents = append(copyEvents, core.SessionEvent{
		Session: newID, Type: core.TypeSessionForked, At: a.deps.Clock.Now(),
		Payload: must(core.SessionForkedData{From: a.id, AtSeq: atSeq}),
	})
	if err := a.deps.Log.Append(ctx, newID, core.Chain(copyEvents)); err != nil {
		return nil, err
	}
	return NewActor(ctx, a.deps, newID)
}

func (a *Actor) Close() {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	cancel := a.cancel
	if a.idleTimer != nil {
		a.idleTimer.Stop()
		a.idleTimer = nil
	}
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.wake()
	a.wg.Wait()
	if a.deps.OnClose != nil {
		a.deps.OnClose(context.Background())
	}
	a.saveSnapshot()
}

func (a *Actor) Closed() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closed
}

func (a *Actor) saveSnapshot() {
	if a.deps.Snapshots == nil {
		return
	}
	a.mu.Lock()
	seq := a.seq
	data := exportProjection(a.proj)
	a.mu.Unlock()
	if seq > 0 {
		_ = a.deps.Snapshots.Save(context.Background(), agentstore.Snapshot{
			Session: a.id, Seq: seq, ProjVersion: ProjectionVersion, Data: data,
		})
	}
}

func (a *Actor) armIdle() {
	timeout := a.deps.IdleTimeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	a.mu.Lock()
	if a.idleTimer != nil {
		a.idleTimer.Stop()
		a.idleTimer = nil
	}
	if !a.running && !a.hasExternalSubsLocked() && !a.closed {
		a.idleTimer = time.AfterFunc(timeout, a.idleClose)
	}
	a.mu.Unlock()
}

func (a *Actor) cancelIdle() {
	a.mu.Lock()
	if a.idleTimer != nil {
		a.idleTimer.Stop()
		a.idleTimer = nil
	}
	a.mu.Unlock()
}

func (a *Actor) hasExternalSubsLocked() bool {
	for sub := range a.subs {
		if !sub.internal {
			return true
		}
	}
	return false
}

func (a *Actor) idleClose() {
	a.mu.Lock()
	if a.running || a.hasExternalSubsLocked() || a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	a.idleTimer = nil
	a.mu.Unlock()
	a.saveSnapshot()
	a.wake()
}

func must(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

func responseText(data json.RawMessage) string {
	var answer core.QuestionResponse
	if json.Unmarshal(data, &answer) != nil {
		return ""
	}
	return answer.Answer
}
