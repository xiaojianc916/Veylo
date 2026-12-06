package session

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"veylo/internal/agent/core"
	agentstore "veylo/internal/agent/store"
)

// fakeRunner executes a scripted turn.
type fakeRunner struct {
	mu    sync.Mutex
	turns []string
	run   func(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error)
}

func (f *fakeRunner) RunTurn(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error) {
	f.mu.Lock()
	f.turns = append(f.turns, in.Text)
	f.mu.Unlock()
	if f.run != nil {
		return f.run(ctx, s, in)
	}
	_ = s.Append(ctx, core.SessionEvent{
		Type: core.TypeMessageAssistant,
		Payload: must(core.MessageData{Message: core.Message{
			ID: "m", Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartText, Text: "reply to " + in.Text}},
		}}),
	})
	return TurnResult{Status: "completed"}, nil
}

func newTestActor(t *testing.T, deps ActorDeps) (*Actor, *agentstore.Memory) {
	t.Helper()
	mem := agentstore.NewMemory()
	if deps.Log == nil {
		deps.Log = mem
	}
	actor, err := NewActor(context.Background(), deps, core.NewSessionID())
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	t.Cleanup(actor.Close)
	return actor, mem
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestSubmitRunsTurnAndProjects(t *testing.T) {
	runner := &fakeRunner{}
	a, _ := newTestActor(t, ActorDeps{Runner: runner})
	if err := a.Submit(context.Background(), TurnInput{Text: "hello"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitFor(t, func() bool { return !a.Snapshot().Running && len(a.Snapshot().Messages) >= 2 })
	snap := a.Snapshot()
	if snap.Messages[0].Role != core.RoleUser || snap.Messages[0].Parts[0].Text != "hello" {
		t.Fatalf("first message = %+v", snap.Messages[0])
	}
	if snap.Messages[1].Parts[0].Text != "reply to hello" {
		t.Fatalf("assistant = %+v", snap.Messages[1])
	}
}

func TestFailedTurnKeepsItsReasonInTheProjection(t *testing.T) {
	runner := &fakeRunner{run: func(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error) {
		return TurnResult{Status: "failed", Reason: "every account is cooling down"}, nil
	}}
	a, _ := newTestActor(t, ActorDeps{Runner: runner})
	if err := a.Submit(context.Background(), TurnInput{Text: "hello"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitFor(t, func() bool { return !a.Snapshot().Running })
	snap := a.Snapshot()
	if snap.TurnStatus != "failed" || snap.TurnReason != "every account is cooling down" {
		t.Fatalf("turn outcome = %q / %q", snap.TurnStatus, snap.TurnReason)
	}

	// A new turn supersedes the old outcome; a stale banner must not sit
	// above a running answer.
	release := make(chan struct{})
	runner.run = func(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error) {
		<-release
		return TurnResult{Status: "completed"}, nil
	}
	if err := a.Submit(context.Background(), TurnInput{Text: "again"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitFor(t, func() bool { return a.Snapshot().Running })
	if snap := a.Snapshot(); snap.TurnStatus != "" || snap.TurnReason != "" {
		t.Fatalf("stale turn outcome while running: %q / %q", snap.TurnStatus, snap.TurnReason)
	}
	close(release)
	waitFor(t, func() bool { return !a.Snapshot().Running })
}

func TestProjectionSnapshotKeepsTurnOutcome(t *testing.T) {
	p := newProjState()
	p.reduce(core.SessionEvent{
		Type:    core.TypeTurnEnded,
		Payload: must(core.TurnEndedData{Status: "failed", Reason: "boom"}),
	})
	restored, ok := importProjection(exportProjection(p))
	if !ok {
		t.Fatal("projection snapshot did not round-trip")
	}
	snap := restored.snapshot()
	if snap.TurnStatus != "failed" || snap.TurnReason != "boom" {
		t.Fatalf("restored outcome = %q / %q", snap.TurnStatus, snap.TurnReason)
	}
}

func TestFollowUpQueuesWhileRunning(t *testing.T) {
	release := make(chan struct{})
	runner := &fakeRunner{run: func(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error) {
		if in.Text == "first" {
			<-release
		}
		return TurnResult{Status: "completed"}, nil
	}}
	a, _ := newTestActor(t, ActorDeps{Runner: runner})
	_ = a.Submit(context.Background(), TurnInput{Text: "first"})
	waitFor(t, func() bool {
		runner.mu.Lock()
		defer runner.mu.Unlock()
		return len(runner.turns) == 1
	})
	if err := a.Submit(context.Background(), TurnInput{Text: "second"}); err != nil {
		t.Fatalf("follow-up: %v", err)
	}
	close(release)
	waitFor(t, func() bool {
		runner.mu.Lock()
		defer runner.mu.Unlock()
		return len(runner.turns) == 2
	})
	if runner.turns[1] != "second" {
		t.Fatalf("turns = %v", runner.turns)
	}
}

func TestSteerDrainsAtStep(t *testing.T) {
	var received []string
	runner := &fakeRunner{run: func(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error) {
		received = s.DrainSteer()
		return TurnResult{Status: "completed"}, nil
	}}
	a, _ := newTestActor(t, ActorDeps{Runner: runner})
	_ = a.Steer(context.Background(), "look left")
	_ = a.Submit(context.Background(), TurnInput{Text: "go"})
	waitFor(t, func() bool { return !a.Snapshot().Running })
	if len(received) != 1 || received[0] != "look left" {
		t.Fatalf("steer = %v", received)
	}
}

func TestCancelEndsTurnCancelled(t *testing.T) {
	runner := &fakeRunner{run: func(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error) {
		<-ctx.Done()
		return TurnResult{Status: "cancelled"}, nil
	}}
	a, _ := newTestActor(t, ActorDeps{Runner: runner})
	_ = a.Submit(context.Background(), TurnInput{Text: "slow"})
	waitFor(t, func() bool { return a.Snapshot().Running })
	a.Cancel("user stopped")
	waitFor(t, func() bool { return !a.Snapshot().Running })
	events, _ := a.deps.Log.Read(context.Background(), a.id, 0, 0)
	found := false
	for _, e := range events {
		if e.Type == core.TypeTurnEnded {
			var data core.TurnEndedData
			_ = json.Unmarshal(e.Payload, &data)
			if data.Status == "cancelled" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("no cancelled turn.ended event")
	}
}

func TestSubscriptionCursorDeliversAllEvents(t *testing.T) {
	runner := &fakeRunner{}
	a, _ := newTestActor(t, ActorDeps{Runner: runner})
	sub := a.Subscribe(SubOptions{From: 0})
	defer sub.Close()

	// Produce several turns without reading, then read: a slow subscriber
	// lags but never loses events.
	for i := 0; i < 3; i++ {
		_ = a.Submit(context.Background(), TurnInput{Text: "t"})
		waitFor(t, func() bool { return !a.Snapshot().Running })
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var all []core.SessionEvent
	for len(all) < 3*4 {
		batch, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		all = append(all, batch.Events...)
	}
	for i := 1; i < len(all); i++ {
		if all[i].Seq != all[i-1].Seq+1 {
			t.Fatalf("sequences not contiguous at %d: %d then %d", i, all[i-1].Seq, all[i].Seq)
		}
	}
}

func TestLiveStateIsMerged(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	runner := &fakeRunner{run: func(ctx context.Context, s *Actor, in TurnInput) (TurnResult, error) {
		s.UpdateLive(func(l *LiveState) { l.Step = 1; l.Text = "par" })
		s.UpdateLive(func(l *LiveState) { l.Text += "tial" })
		close(started)
		<-release
		return TurnResult{Status: "completed"}, nil
	}}
	a, _ := newTestActor(t, ActorDeps{Runner: runner})
	sub := a.Subscribe(SubOptions{LatestOnly: true})
	defer sub.Close()
	_ = a.Submit(context.Background(), TurnInput{Text: "go"})
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	batch, err := sub.Next(ctx)
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if batch.Live == nil || batch.Live.Text != "partial" {
		t.Fatalf("live = %+v", batch.Live)
	}
	close(release)
	waitFor(t, func() bool { return !a.Snapshot().Running })
	if a.Live() != nil {
		t.Fatalf("live state survived the turn: %+v", a.Live())
	}
}

func TestRecoveryRepairsInterruptedTurn(t *testing.T) {
	mem := agentstore.NewMemory()
	drafts := mem.Drafts()
	sid := core.NewSessionID()
	ctx := context.Background()
	turn := core.NewTurnID()
	call := core.ToolCall{ID: core.NewCallID(), Name: "edit", Args: json.RawMessage(`{}`)}
	interaction := core.Interaction{ID: core.NewInteractionID(), Kind: core.InteractionApproval, Session: sid}
	seed := []core.SessionEvent{
		{Type: core.TypeSessionCreated},
		{Type: core.TypeMessageUser, Turn: turn, Payload: must(core.MessageData{Message: core.Message{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "do it"}}}})},
		{Type: core.TypeTurnStarted, Turn: turn},
		{Type: core.TypeMessageAssistant, Turn: turn, Payload: must(core.MessageData{Message: core.Message{Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartText, Text: "working"},
			{Kind: core.PartToolCall, Call: &call},
		}}})},
		{Type: core.TypeToolDecided, Turn: turn, Payload: must(core.ToolDecidedData{Call: call.ID, Name: "edit", Decision: "allow"})},
		{Type: core.TypeToolStarted, Turn: turn, Payload: must(core.ToolStartedData{Call: call.ID, Name: "edit"})},
		{Type: core.TypeInteractionRequested, Turn: turn, Payload: must(core.InteractionRequestedData{Interaction: interaction})},
	}
	if err := mem.Append(ctx, sid, seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	_ = drafts.Put(ctx, agentstore.Draft{Session: sid, Step: 1, Text: "partial answer"})

	actor, err := NewActor(ctx, ActorDeps{Log: mem, Drafts: drafts}, sid)
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	defer actor.Close()

	events, _ := mem.Read(ctx, sid, 0, 0)
	var interruptedFinished, ended, resolved, recovery bool
	var executed core.ExecutedFlag
	var draftKept bool
	for _, e := range events {
		switch e.Type {
		case core.TypeToolFinished:
			var data core.ToolFinishedData
			_ = json.Unmarshal(e.Payload, &data)
			if data.Call == call.ID && data.Status == "interrupted" {
				interruptedFinished = true
				executed = data.Executed
			}
		case core.TypeMessageAssistant:
			var data core.MessageData
			_ = json.Unmarshal(e.Payload, &data)
			if data.Message.Truncated && data.Message.Parts[0].Text == "partial answer" {
				draftKept = true
			}
		case core.TypeInteractionResolved:
			var data core.InteractionResolvedData
			_ = json.Unmarshal(e.Payload, &data)
			if data.ID == interaction.ID && data.By == "expired" {
				resolved = true
			}
		case core.TypeTurnEnded:
			var data core.TurnEndedData
			_ = json.Unmarshal(e.Payload, &data)
			if data.Status == "interrupted" {
				ended = true
			}
		case core.TypeRecoveryApplied:
			recovery = true
		}
	}
	if !interruptedFinished || executed != core.ExecutedUnknown {
		t.Fatalf("tool repair: finished=%v executed=%q", interruptedFinished, executed)
	}
	if !draftKept || !resolved || !ended || !recovery {
		t.Fatalf("repairs: draft=%v resolved=%v ended=%v recovery=%v", draftKept, resolved, ended, recovery)
	}

	// Idempotent: opening again adds nothing.
	before := len(events)
	second, err := NewActor(ctx, ActorDeps{Log: mem, Drafts: drafts}, sid)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	defer second.Close()
	after, _ := mem.Read(ctx, sid, 0, 0)
	if len(after) != before {
		t.Fatalf("second open appended %d events", len(after)-before)
	}
}

func TestForkIsIndependent(t *testing.T) {
	runner := &fakeRunner{}
	mem := agentstore.NewMemory()
	a, err := NewActor(context.Background(), ActorDeps{Log: mem, Runner: runner}, core.NewSessionID())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	_ = a.Submit(context.Background(), TurnInput{Text: "one"})
	waitFor(t, func() bool { return !a.Snapshot().Running })
	head, _ := mem.Head(context.Background(), a.ID())
	fork, err := a.Fork(context.Background(), head)
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	defer fork.Close()
	if fork.ID() == a.ID() {
		t.Fatal("fork reused the session id")
	}
	if len(fork.Snapshot().Messages) != 2 {
		t.Fatalf("fork messages = %d", len(fork.Snapshot().Messages))
	}
	// Deleting the original leaves the fork readable.
	_ = mem.Delete(context.Background(), a.ID())
	if len(fork.Snapshot().Messages) != 2 {
		t.Fatal("fork depended on the original log")
	}
}

func TestEverySubscriberGetsAWakeup(t *testing.T) {
	a, _ := newTestActor(t, ActorDeps{Runner: &fakeRunner{}})
	first := a.Subscribe(SubOptions{From: 0})
	defer first.Close()
	second := a.Subscribe(SubOptions{From: 0})
	defer second.Close()

	if err := a.Append(context.Background(), core.SessionEvent{Type: core.TypeMessageUser,
		Payload: must(core.MessageData{Message: core.Message{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "hi"}}}})}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for name, sub := range map[string]*Subscription{"first": first, "second": second} {
		batch, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("%s Next: %v", name, err)
		}
		if len(batch.Events) != 1 || batch.Events[0].Type != core.TypeMessageUser {
			t.Fatalf("%s batch = %+v", name, batch)
		}
	}
}

func TestRecoveryAttachesSubagentPartialReport(t *testing.T) {
	mem := agentstore.NewMemory()
	ctx := context.Background()
	parent := core.NewSessionID()
	child := core.NewSessionID()
	turn := core.NewTurnID()
	call := core.ToolCall{ID: core.NewCallID(), Name: "task", Args: json.RawMessage(`{"agent":"Explore","prompt":"x"}`)}
	seed := []core.SessionEvent{
		{Type: core.TypeTurnStarted, Turn: turn},
		{Type: core.TypeMessageAssistant, Turn: turn, Payload: must(core.MessageData{Message: core.Message{Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartToolCall, Call: &call},
		}}})},
		{Type: core.TypeToolDecided, Turn: turn, Payload: must(core.ToolDecidedData{Call: call.ID, Name: "task", Decision: "allow"})},
		{Type: core.TypeToolStarted, Turn: turn, Payload: must(core.ToolStartedData{Call: call.ID, Name: "task"})},
		{Type: core.TypeSubagentSpawned, Payload: must(core.SubagentSpawnedData{Child: child, Call: call.ID, Agent: "Explore"})},
	}
	if err := mem.Append(ctx, parent, seed); err != nil {
		t.Fatal(err)
	}
	// The child got as far as one assistant message before the crash.
	if err := mem.Append(ctx, child, []core.SessionEvent{
		{Type: core.TypeTurnStarted, Turn: "child-turn"},
		{Type: core.TypeMessageAssistant, Turn: "child-turn", Payload: must(core.MessageData{Message: core.Message{
			Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartText, Text: "found it in a.go:10"}},
		}})},
	}); err != nil {
		t.Fatal(err)
	}
	actor, err := NewActor(ctx, ActorDeps{Log: mem}, parent)
	if err != nil {
		t.Fatal(err)
	}
	defer actor.Close()
	events, _ := mem.Read(ctx, parent, 0, 0)
	found := false
	for _, e := range events {
		if e.Type != core.TypeToolFinished {
			continue
		}
		var data core.ToolFinishedData
		_ = json.Unmarshal(e.Payload, &data)
		if data.Call != call.ID || data.Result == nil {
			continue
		}
		text := data.Result.Message.Parts[0].Text
		if strings.Contains(text, "Partial report") && strings.Contains(text, "a.go:10") {
			found = true
		}
	}
	if !found {
		t.Fatalf("events = %+v", events)
	}
}
