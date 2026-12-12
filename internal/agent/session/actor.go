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

// Runner executes one turn. The loop package implements it; the session actor
// only sequences commands and events, which is what keeps a single writer.
type Runner interface {
	RunTurn(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error)
}

// TurnInput is one user turn.
type TurnInput struct {
	Text  string
	Model string
	Mode  string
	// Workspace scopes prompt sources such as skills.
	Workspace string
	// Turn is set by the actor before the runner starts; runners use it when
	// they append events.
	Turn core.TurnID
}

type TurnResult struct {
	Status string // completed | cancelled | failed | interrupted
	Reason string
	// Code is a stable error class for a failed turn (auth, invalid_request,
	// rate_limited, server_error, network, error), so the UI can explain it
	// without parsing a provider's message.
	Code  string
	Usage core.TokenUsage
	Model string
}

// ActorDeps are the actor's ports.
type ActorDeps struct {
	Log       agentstore.EventLog
	Snapshots agentstore.SnapshotStore
	Drafts    agentstore.DraftStore
	Clock     clock.Clock
	Runner    Runner
	// Rewinder restores a turn's files. Nil disables rewind.
	Rewinder Rewinder
	// OnClose runs once when the actor closes, for SessionEnd hooks. It is
	// called after the turn goroutine has stopped, so it cannot race a tool.
	OnClose func(ctx context.Context)
	// PromptSubmit runs UserPromptSubmit hooks before the user message is
	// written. It returns context to append and a reason to reject the prompt.
	PromptSubmit func(ctx context.Context, session core.SessionID, turn core.TurnID, text string) (added, deny string)
	// IdleTimeout closes the actor after this long without a subscriber or a
	// running turn. Zero means ten minutes.
	IdleTimeout time.Duration
	// Model is the default model name; Toolset is the frozen tool-set digest.
	// Both are recorded in turn.started.
	Model   string
	Toolset string
	// ToolMap resolves the current tool set's digest and mapping. The actor
	// records the mapping when the digest changed, so a new or removed tool is
	// visible in history without writing it every turn.
	ToolMap func() (digest string, tools map[string]string)
	// BranchSummary accounts for the branch a leaf move leaves behind, so the
	// branch that continues knows what was already tried. Nil skips the summary;
	// an error cancels the move.
	BranchSummary func(ctx context.Context, abandoned []core.Message) (string, core.TokenUsage, error)
}

// RestorePlan is what a rollback can do for a turn, without changing anything.
// It is the session's own shape so the actor never imports the change package.
type RestorePlan struct {
	Turn core.TurnID
	// Exact files that can be restored byte for byte.
	Exact []RestoreFile
	// Snapshot is the revision a workspace snapshot can restore to.
	Snapshot string
	// Degraded means the workspace was too large to snapshot.
	Degraded bool
	// Conflicts are files the user changed after the agent wrote them.
	Conflicts []RestoreConflict
	// Irreversible lists effects a rollback cannot undo.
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

// Rewinder is implemented by the composition root over the change tracker.
type Rewinder interface {
	PlanRestore(ctx context.Context, turn core.TurnID) (RestorePlan, error)
	Restore(ctx context.Context, turn core.TurnID, keep map[string]bool) (RestoreResult, error)
}

// Actor owns one session: its log, projections, subscribers and live state.
// Every write goes through Append, which assigns the sequence under a lock.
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

	// idleTimer closes an unused session so its projection is not kept in
	// memory forever. Subscribers and running turns cancel it.
	idleTimer *time.Timer
	// lastToolset is the digest recorded by the previous turn.
	lastToolset string
	// broken latches a failed durable write. The projection can no longer be
	// trusted to match the log, so further appends are refused until reopen.
	broken error
	// leaf is the entry the next append continues from. It is set at reservation
	// time, not when the projection catches up: parallel writers reserve before
	// they write, and each one has to chain onto the previous reservation.
	leaf uint64
	// applied is the newest sequence the projection has seen, contiguous from the
	// start. waiting holds appends that finished before an earlier one, so the
	// reducer still sees entries in sequence order.
	applied uint64
	waiting map[uint64][]core.SessionEvent
	// snapAt is the sequence of the newest saved snapshot, so an append knows
	// when another 500 entries have landed.
	snapAt uint64

	wg sync.WaitGroup
}

// RingSize bounds the in-memory event buffer. A subscriber further behind
// reads the log by cursor instead.
const RingSize = 2048

// LiveState is the merged streaming state of the current step. Subscribers
// receive a copy; writers merge deltas instead of queueing them.
type LiveState struct {
	Version uint64
	Step    int
	// Phase mirrors core.TurnPhase so the UI can explain a long wait
	// (streaming vs executing a tool vs waiting for approval).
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

// NewActor opens a session actor: it loads the newest projection snapshot,
// replays the rest of the log, and repairs any interrupted turn.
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
		// A snapshot is only a prefix of the active path when its own leaf is the
		// entry it was taken at; otherwise the session was navigated after it.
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
		// The snapshot sits on the active path and the tail only extends it.
		for _, e := range events {
			a.apply(e)
		}
		a.applied = a.seq
		return nil
	}
	all := events
	if haveSnapshot {
		// A leaf move after the snapshot means the tail is not one path; replay
		// the log and keep the active branch.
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
	// A path can end before the log head when another branch is newer; the next
	// append still has to continue past every assigned sequence.
	if head > a.seq {
		a.seq = head
	}
	a.leaf = a.proj.leaf
	a.applied = a.seq
	return nil
}

// apply adds an event to the in-memory state; during load the caller holds no
// lock.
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

// Recent returns the newest events, for a debug inspector or an audit view.
// It copies under the actor lock and never blocks a writer.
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

// Append writes events as the session's single writer: it assigns sequence
// numbers, persists them, then makes them visible to readers.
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
	// Topology belongs to the single writer, like the sequence: the first entry
	// continues from the leaf, and the rest chain onto the entry before them.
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
		// A hole in the log breaks the parent chain, so the actor fails closed
		// rather than pretending the in-memory state is still durable.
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

// wake notifies every subscriber that new events or live state exist. Each
// subscription has a one-slot channel, so one slow reader cannot swallow
// another's wakeup; repeated signals coalesce.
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

// UpdateLive merges a streaming update. The function must be quick; it runs
// under the actor's lock.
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

// Live returns a copy of the live state, or nil.
func (a *Actor) Live() *LiveState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.live.clone()
}

// Submit starts a turn, or queues a follow-up when one is running.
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
	// The resolved session defaults are what the runner must use. Passing only
	// the caller's input would ignore a model or mode set on the session: the
	// loop falls back to the runtime default and the turn.started event would
	// describe a model the request never used.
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
		// With no follow-up and no subscriber, the session becomes eligible for
		// idle reclamation after the timeout.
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

// Compact runs a manual summary compaction through the runner's optional
// Compactor interface. A running turn owns the history, so compaction is
// rejected until it ends rather than racing the model step.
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

// Steer queues a message for the current turn; the loop drains it at a step
// boundary.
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

// SetModel switches the model at the next turn boundary: the actor records it,
// the loop reads Snapshot().Model when it starts.
func (a *Actor) SetModel(ctx context.Context, model string) error {
	return a.Append(ctx, core.SessionEvent{Type: core.TypeSessionModel, Payload: must(core.ModelSetData{Model: model})})
}

// SetMode switches the permission mode at the next turn boundary.
func (a *Actor) SetMode(ctx context.Context, mode string) error {
	return a.Append(ctx, core.SessionEvent{Type: core.TypeSessionMode, Payload: must(core.ModeSetData{Mode: mode})})
}

// PlanRestore reports what rolling back turn would change, without touching
// the workspace. The UI shows exact, best-effort and irreversible work from it
// before asking the user.
func (a *Actor) PlanRestore(ctx context.Context, turn core.TurnID) (RestorePlan, error) {
	if a.deps.Rewinder == nil {
		return RestorePlan{}, errs.Newf(errs.ErrUnsupported, "session has no change tracker")
	}
	return a.deps.Rewinder.PlanRestore(ctx, turn)
}

// Rewind restores the files a turn changed. Conversation rollback is separate
// (a fork at the turn's start), because the log is append-only and the original
// history is never destroyed.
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

// Respond answers a pending interaction. An answer to an expired question is
// submitted as a new user message ("补答").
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
	// The interaction expired across a restart: submit the answer as text so
	// the model sees it, starting a new turn.
	if text := responseText(resp.Data); text != "" {
		return a.Submit(ctx, TurnInput{Text: "About your earlier question: " + text})
	}
	return errs.Newf(errs.ErrNotFound, "interaction %s", id)
}

// RequestInteraction blocks until the user answers or ctx ends.
func (a *Actor) RequestInteraction(ctx context.Context, in core.Interaction) (core.Response, error) {
	if !in.Deadline.IsZero() {
		// Headless and automation callers set a deadline; when it passes the
		// interaction expires instead of blocking a turn forever.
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

// BranchBefore moves the leaf to the entry before the turn that userMsg opened
// and returns that message's text, so the caller can put it back in the
// composer. It is the timeline's "continue from here": the branch that was
// abandoned stays in the log.
func (a *Actor) BranchBefore(ctx context.Context, userMsg string, opts NavigateOptions) (string, error) {
	events, err := a.deps.Log.Read(ctx, a.id, 0, 0)
	if err != nil {
		return "", err
	}
	path := pathTo(events, leafOf(events, 0))
	var seq uint64
	var turn core.TurnID
	var text string
	for _, e := range path {
		if e.Type != core.TypeMessageUser {
			continue
		}
		var data core.MessageData
		if json.Unmarshal(e.Payload, &data) != nil || string(data.Message.ID) != userMsg {
			continue
		}
		seq, turn, text = e.Seq, e.Turn, messageText(data.Message)
		break
	}
	if seq == 0 {
		return "", errs.Newf(errs.ErrNotFound, "no turn starts with message %q", userMsg)
	}
	to := turnStartParent(path, turn)
	if to == 0 {
		return text, errs.Newf(errs.ErrInvalid, "this is the first turn; there is nothing before it")
	}
	if err := a.Navigate(ctx, to, opts); err != nil {
		return "", err
	}
	return text, nil
}

// NavigateOptions says where a leaf move goes and why.
type NavigateOptions struct {
	// Reason is recorded with the move, for the tree view and diagnostics.
	Reason string
	// Summarize asks the configured summarizer to account for the abandoned
	// branch. It costs a model call, so it is off unless the caller asks.
	Summarize bool
}

// Navigate moves the leaf to an earlier entry, so the next turn continues from
// there instead of from the newest one. History is not rewritten: the abandoned
// branch stays in the log and stays readable, it simply is not on the active
// path any more. It refuses while a turn is running, because moving the leaf
// mid-turn would let an in-flight tool call land on an abandoned branch.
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
		// Parented to the target, so it is part of the new branch and the next
		// append chains onto it.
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

// rebuild replays the path that ends at leaf into a fresh reducer. It only runs
// when the leaf moves; appends after that are incremental again.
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
	// A leaf behind the log head leaves the projection behind it; the next append
	// still has to continue past every assigned sequence.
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

// pathEvents returns the entries on the active path, oldest first. Repair and
// diagnostics read the session through this, so an abandoned branch is never
// mistaken for work in progress.
func (a *Actor) pathEvents(ctx context.Context) ([]core.SessionEvent, error) {
	events, err := a.deps.Log.Read(ctx, a.id, 0, 0)
	if err != nil || !hasBranchMove(events) {
		return events, err
	}
	return pathTo(events, leafOf(events, 0)), nil
}

// Fork copies the path that ends at atSeq into a new session. The new session is
// independent: deletion of either one leaves the other intact. Copying the path
// rather than the file prefix means a fork of an abandoned branch starts from
// that branch, not from whatever happened to be appended last.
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
		// A branch move carries no content; the copied path is linear.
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

// Closed reports that the actor is idle-closed or explicitly closed. A caller
// holding a cached actor reopens the session when it sees true.
func (a *Actor) Closed() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closed
}

// saveSnapshot persists the projection at the current head. It is the idle
// boundary: reopening reads the snapshot and only the tail after it.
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

// armIdle starts the idle countdown. A running turn or a subscriber cancels it.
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

// hasExternalSubsLocked reports a subscriber that means someone is watching.
// Internal watchers (usage, recovery) do not count.
func (a *Actor) hasExternalSubsLocked() bool {
	for sub := range a.subs {
		if !sub.internal {
			return true
		}
	}
	return false
}

// idleClose closes an actor nobody is using. It rechecks under the lock so a
// subscriber that arrived first wins.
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

// must encodes a payload, panicking only for types this package controls.
func must(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// responseText is the text of an answer that arrived after its interaction
// expired. Only a free-text question answer has one.
func responseText(data json.RawMessage) string {
	var answer core.QuestionResponse
	if json.Unmarshal(data, &answer) != nil {
		return ""
	}
	return answer.Answer
}
