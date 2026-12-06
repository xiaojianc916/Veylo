package session

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"poietica/internal/agent/core"
	agentstore "poietica/internal/agent/store"
	"poietica/internal/kit/clock"
	"poietica/internal/kit/errs"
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

// TurnResult is how a turn ended. The actor writes turn.ended with it.
type TurnResult struct {
	Status string // completed | cancelled | failed | interrupted
	Reason string
	Usage  core.TokenUsage
	Model  string
}

// ActorDeps are the actor's ports.
type ActorDeps struct {
	Log       agentstore.EventLog
	Snapshots agentstore.SnapshotStore
	Drafts    agentstore.DraftStore
	Clock     clock.Clock
	Runner    Runner
	// Model is the default model name; Toolset is the frozen tool-set digest.
	// Both are recorded in turn.started.
	Model   string
	Toolset string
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

	wg sync.WaitGroup
}

// RingSize bounds the in-memory event buffer. A subscriber further behind
// reads the log by cursor instead.
const RingSize = 2048

// LiveState is the merged streaming state of the current step. Subscribers
// receive a copy; writers merge deltas instead of queueing them.
type LiveState struct {
	Version   uint64
	Step      int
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
		id: id, deps: deps, proj: newProjState(),
		subs:    map[*Subscription]struct{}{},
		pending: map[core.InteractionID]chan core.Response{},
	}
	if deps.Runner != nil {
		// A runner is required for turns; recovery and reading work without one.
	}
	replayed, err := a.load(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.recover(ctx, replayed); err != nil {
		return nil, err
	}
	return a, nil
}

// load reads the snapshot and the log tail after it.
func (a *Actor) load(ctx context.Context) ([]core.SessionEvent, error) {
	var from uint64
	if a.deps.Snapshots != nil {
		snap, err := a.deps.Snapshots.Load(ctx, a.id, ProjectionVersion)
		if err == nil {
			if p, ok := importProjection(snap.Data); ok {
				a.proj = p
				from = snap.Seq
				a.seq = snap.Seq
			}
		}
	}
	events, err := a.deps.Log.Read(ctx, a.id, from, 0)
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		a.apply(e)
	}
	return events, nil
}

// apply adds an event to the in-memory state. Caller holds no lock when this
// is used during load.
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

// ID returns the session.
func (a *Actor) ID() core.SessionID { return a.id }

// Seq returns the last assigned sequence.
func (a *Actor) Seq() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.seq
}

// Append writes events as the session's single writer. It assigns sequence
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
	now := a.deps.Clock.Now()
	for i := range events {
		events[i].Session = a.id
		events[i].Seq = a.seq + uint64(i) + 1
		events[i].At = now
	}
	a.mu.Unlock()

	if err := a.deps.Log.Append(ctx, a.id, events); err != nil {
		return err
	}

	a.mu.Lock()
	for _, e := range events {
		a.apply(e)
	}
	shouldSnapshot := a.deps.Snapshots != nil && a.seq%500 == 0
	var data []byte
	var snapSeq uint64
	if shouldSnapshot {
		data = exportProjection(a.proj)
		snapSeq = a.seq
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
// subscription has its own one-slot channel, so one slow reader cannot swallow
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

// Snapshot returns the current projection.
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

// startTurn appends the user message and turn.started, then runs the turn.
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
	turn := core.NewTurnID()
	msg := core.Message{
		ID: string(core.NewCallID()), Role: core.RoleUser,
		Parts:     []core.Part{{Kind: core.PartText, Text: in.Text}},
		CreatedAt: a.deps.Clock.Now(),
	}
	if err := a.Append(ctx,
		core.SessionEvent{Type: core.TypeMessageUser, Turn: turn, Payload: must(core.MessageData{Message: msg})},
		core.SessionEvent{Type: core.TypeTurnStarted, Turn: turn, Payload: must(core.TurnStartedData{
			Model: model, Mode: mode, Toolset: a.deps.Toolset,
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

// runTurn runs the runner and settles the turn.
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
	payload := core.TurnEndedData{Status: res.Status, Reason: res.Reason, Usage: res.Usage, Model: res.Model}
	_ = a.Append(context.Background(), core.SessionEvent{Type: core.TypeTurnEnded, Turn: turn, Payload: must(payload)})
}

// modelAndMode returns the current settings.
func (a *Actor) modelAndMode() (string, string) {
	snap := a.Snapshot()
	return snap.Model, snap.Mode
}

// Steer queues a message for the current turn; the loop drains it at a step
// boundary.
func (a *Actor) Steer(_ context.Context, text string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.steers = append(a.steers, text)
	return nil
}

// DrainSteer returns the queued steer messages.
func (a *Actor) DrainSteer() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := append([]string(nil), a.steers...)
	a.steers = nil
	return out
}

// Cancel stops the running turn.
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
	// The interaction expired across a restart: submit the answer as text.
	if len(resp.Data) > 0 {
		var text string
		if json.Unmarshal(resp.Data, &text) == nil && text != "" {
			return a.Submit(ctx, TurnInput{Text: "About your earlier question: " + text})
		}
	}
	return errs.Newf(errs.ErrNotFound, "interaction %s", id)
}

// RequestInteraction blocks until the user answers or ctx ends.
func (a *Actor) RequestInteraction(ctx context.Context, in core.Interaction) (core.Response, error) {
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

// Fork copies events up to atSeq into a new session. The new session is
// independent: deletion of either one leaves the other intact.
func (a *Actor) Fork(ctx context.Context, atSeq uint64) (*Actor, error) {
	events, err := a.deps.Log.Read(ctx, a.id, 0, 0)
	if err != nil {
		return nil, err
	}
	newID := core.NewSessionID()
	var copyEvents []core.SessionEvent
	for _, e := range events {
		if e.Seq > atSeq {
			break
		}
		e.Session = newID
		e.Seq = 0
		copyEvents = append(copyEvents, e)
	}
	if err := a.deps.Log.Append(ctx, newID, copyEvents); err != nil {
		return nil, err
	}
	forked := must(core.SessionForkedData{From: a.id, AtSeq: atSeq})
	if err := a.deps.Log.Append(ctx, newID, []core.SessionEvent{{
		Session: newID, Type: core.TypeSessionForked, At: a.deps.Clock.Now(), Payload: forked,
	}}); err != nil {
		return nil, err
	}
	return NewActor(ctx, a.deps, newID)
}

// Close stops the actor and its subscribers.
func (a *Actor) Close() {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	cancel := a.cancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.wake()
	a.wg.Wait()
}

// must encodes a payload, panicking only for types this package controls.
func must(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// now returns the actor's clock time.
func (a *Actor) now() time.Time { return a.deps.Clock.Now() }
