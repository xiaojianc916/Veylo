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

func appendMessage(t *testing.T, a *Actor, role core.Role, text string) uint64 {
	t.Helper()
	typ := core.TypeMessageUser
	if role == core.RoleAssistant {
		typ = core.TypeMessageAssistant
	}
	msg := core.Message{Role: role, ID: string(core.NewCallID()), Parts: []core.Part{{Kind: core.PartText, Text: text}}}
	if err := a.Append(context.Background(), core.SessionEvent{
		Type: typ, Payload: must(core.MessageData{Message: msg}),
	}); err != nil {
		t.Fatalf("append %q: %v", text, err)
	}
	return a.Seq()
}

// appendTurn writes a whole turn the way the actor and the loop do: turn.started,
// the user message and the answer, all carrying the turn id. It returns the user
// message id and the turn id.
func appendTurn(t *testing.T, a *Actor, question, answer string) (string, core.TurnID) {
	t.Helper()
	turn := core.NewTurnID()
	q := core.Message{Role: core.RoleUser, ID: string(core.NewCallID()),
		Parts: []core.Part{{Kind: core.PartText, Text: question}}}
	r := core.Message{Role: core.RoleAssistant, ID: string(core.NewCallID()),
		Parts: []core.Part{{Kind: core.PartText, Text: answer}}}
	if err := a.Append(context.Background(),
		core.SessionEvent{Type: core.TypeTurnStarted, Turn: turn,
			Payload: must(core.TurnStartedData{Model: "m", Mode: "auto"})},
		core.SessionEvent{Type: core.TypeMessageUser, Turn: turn,
			Payload: must(core.MessageData{Message: q})},
		core.SessionEvent{Type: core.TypeMessageAssistant, Turn: turn,
			Payload: must(core.MessageData{Message: r})},
	); err != nil {
		t.Fatalf("append turn: %v", err)
	}
	return q.ID, turn
}

func messageTexts(p Projection) []string {
	out := make([]string, 0, len(p.Messages))
	for _, m := range p.Messages {
		var b strings.Builder
		for _, part := range m.Parts {
			if part.Kind == core.PartText {
				b.WriteString(part.Text)
			}
		}
		out = append(out, b.String())
	}
	return out
}

// TestNavigateSplitsTheTranscript covers the core tree rule: moving the leaf
// changes what the model and the transcript see, without deleting the branch
// that was left behind.
func TestNavigateSplitsTheTranscript(t *testing.T) {
	actor, mem := newTestActor(t, ActorDeps{})
	ctx := context.Background()
	first := appendMessage(t, actor, core.RoleUser, "one")
	appendMessage(t, actor, core.RoleAssistant, "answer one")

	if err := actor.Navigate(ctx, first, NavigateOptions{Reason: "try another way"}); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	appendMessage(t, actor, core.RoleAssistant, "answer two")

	proj := actor.Snapshot()
	got := messageTexts(proj)
	if len(got) != 2 || got[0] != "one" || got[1] != "answer two" {
		t.Fatalf("messages = %v, want the new branch only", got)
	}
	if proj.Leaf != actor.Seq() {
		t.Fatalf("leaf = %d, want the newest entry", proj.Leaf)
	}
	// The abandoned answer is still in the log, with its own parent.
	events, _ := mem.Read(ctx, actor.ID(), 0, 0)
	found := false
	for _, e := range events {
		var data core.MessageData
		if e.Type == core.TypeMessageAssistant && decodeMessage(e, &data) == nil &&
			strings.Contains(textOf(data.Message), "answer one") {
			found = true
			if e.Parent == 0 || e.Parent != first {
				t.Fatalf("abandoned entry parent = %d, want %d", e.Parent, first)
			}
		}
	}
	if !found {
		t.Fatal("the abandoned branch left the log")
	}
}

// TestReopenKeepsTheBranch covers both replay paths: with a fresh snapshot the
// session continues from its leaf, and a snapshot taken before the move is
// discarded in favour of a full replay.
func TestReopenKeepsTheBranch(t *testing.T) {
	ctx := context.Background()
	mem := agentstore.NewMemory()
	id := core.NewSessionID()
	deps := ActorDeps{Log: mem}

	first, err := NewActor(ctx, deps, id)
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	user := appendMessage(t, first, core.RoleUser, "one")
	appendMessage(t, first, core.RoleAssistant, "abandoned")
	if err := first.Navigate(ctx, user, NavigateOptions{}); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	appendMessage(t, first, core.RoleAssistant, "kept")
	first.Close()

	second, err := NewActor(ctx, deps, id)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := messageTexts(second.Snapshot()); len(got) != 2 || got[1] != "kept" {
		t.Fatalf("reopen messages = %v", got)
	}
	// Appending after a reopen has to continue from the leaf, not from the head
	// of the log.
	appendMessage(t, second, core.RoleUser, "after reopen")
	if got := messageTexts(second.Snapshot()); len(got) != 3 || got[2] != "after reopen" {
		t.Fatalf("after reopen = %v", got)
	}
	second.Close()

	third, err := NewActor(ctx, deps, id)
	if err != nil {
		t.Fatalf("reopen again: %v", err)
	}
	defer third.Close()
	if got := messageTexts(third.Snapshot()); len(got) != 3 || got[2] != "after reopen" {
		t.Fatalf("second reopen = %v", got)
	}
}

// TestForkCopiesTheActiveBranch makes sure a fork takes the path that ends at
// the requested entry, not whatever was appended to the file last.
func TestForkCopiesTheActiveBranch(t *testing.T) {
	actor, _ := newTestActor(t, ActorDeps{})
	ctx := context.Background()
	user := appendMessage(t, actor, core.RoleUser, "one")
	appendMessage(t, actor, core.RoleAssistant, "abandoned")
	if err := actor.Navigate(ctx, user, NavigateOptions{}); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	head := appendMessage(t, actor, core.RoleAssistant, "branch head")

	fork, err := actor.Fork(ctx, head)
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	defer fork.Close()
	got := messageTexts(fork.Snapshot())
	if len(got) != 2 || got[1] != "branch head" {
		t.Fatalf("fork messages = %v", got)
	}
}

// TestChainedLogReadsAsOneChain covers a fixture (or a fork) that writes its
// whole journal at once: core.Chain numbers it and links it, and the session
// opens as one conversation.
func TestChainedLogReadsAsOneChain(t *testing.T) {
	ctx := context.Background()
	mem := agentstore.NewMemory()
	id := core.NewSessionID()
	var events []core.SessionEvent
	for _, text := range []string{"one", "two", "three"} {
		role, typ := core.RoleUser, core.TypeMessageUser
		if text != "one" {
			role, typ = core.RoleAssistant, core.TypeMessageAssistant
		}
		msg := core.Message{Role: role, ID: string(core.NewCallID()), Parts: []core.Part{{Kind: core.PartText, Text: text}}}
		events = append(events, core.SessionEvent{Type: typ, Payload: must(core.MessageData{Message: msg})})
	}
	if err := mem.Append(ctx, id, core.Chain(events)); err != nil {
		t.Fatalf("append: %v", err)
	}
	actor, err := NewActor(ctx, ActorDeps{Log: mem}, id)
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	defer actor.Close()
	got := messageTexts(actor.Snapshot())
	if len(got) != 3 {
		t.Fatalf("messages = %v, want all three", got)
	}
}

// TestPathToFollowsParents exercises the walk directly, including a parent that
// points at an earlier entry and a move that is not on the path.
func TestPathToFollowsParents(t *testing.T) {
	events := []core.SessionEvent{
		{Seq: 1},
		{Seq: 2, Parent: 1},
		{Seq: 3, Parent: 1}, // another branch
		{Seq: 4, Type: core.TypeBranchMoved, Parent: 2, Payload: must(core.BranchMovedData{From: 2, To: 3})},
		{Seq: 5, Parent: 3},
	}
	path := pathTo(events, 5)
	seqs := make([]uint64, 0, len(path))
	for _, e := range path {
		seqs = append(seqs, e.Seq)
	}
	if len(seqs) != 3 || seqs[0] != 1 || seqs[1] != 3 || seqs[2] != 5 {
		t.Fatalf("path = %v", seqs)
	}
	if got := leafOf(events, 0); got != 5 {
		t.Fatalf("leaf = %d, want 5", got)
	}
	// A chain built for a fixture or a fork reads as one path.
	linear := core.Chain([]core.SessionEvent{{}, {}, {}, {}})
	if got := pathTo(linear, 4); len(got) != 4 {
		t.Fatalf("linear path = %d entries", len(got))
	}
}

func decodeMessage(e core.SessionEvent, out *core.MessageData) error {
	return json.Unmarshal(e.Payload, out)
}

func textOf(m core.Message) string {
	var b strings.Builder
	for _, part := range m.Parts {
		if part.Kind == core.PartText {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

// TestConcurrentAppendsKeepTheChain covers parallel tool calls: each one appends
// its own event, so sequence numbers are reserved before the durable write and
// the leaf never ends up behind an entry that already landed.
func TestConcurrentAppendsKeepTheChain(t *testing.T) {
	ctx := context.Background()
	mem := agentstore.NewMemory()
	id := core.NewSessionID()
	deps := ActorDeps{Log: mem, Snapshots: mem}
	actor, err := NewActor(ctx, deps, id)
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			call := core.NewCallID()
			_ = actor.Append(ctx, core.SessionEvent{
				Type: core.TypeToolFinished,
				Payload: must(core.ToolFinishedData{
					Call: call, Name: "read", Status: "ok", Executed: core.ExecutedNo,
					Result: &core.MessageData{Message: core.Message{
						Role: core.RoleTool, Parts: []core.Part{{Kind: core.PartText, Text: "out"}},
					}},
				}),
			})
		}()
	}
	wg.Wait()
	events, err := mem.Read(ctx, id, 0, 0)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	seen := map[uint64]bool{}
	for _, e := range events {
		if seen[e.Seq] {
			t.Fatalf("sequence %d handed out twice", e.Seq)
		}
		seen[e.Seq] = true
	}
	// Every entry is still one chain: the path from the leaf reaches all of them.
	if got := pathTo(events, actor.Snapshot().Leaf); len(got) != len(events) {
		t.Fatalf("path has %d of %d entries", len(got), len(events))
	}
	// The close-time snapshot must not sit ahead of what the projection applied:
	// reopening from it would skip the entries in between.
	head := actor.Seq()
	actor.Close()
	reopened, err := NewActor(ctx, deps, id)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	if reopened.Seq() != head {
		t.Fatalf("reopened at %d, want %d", reopened.Seq(), head)
	}
}

// TestNavigateSummarizesTheAbandonedBranch covers summary-on-move: the branch
// that continues gets an account of what the other one tried, and a summarizer
// failure cancels the move instead of abandoning a branch silently.
func TestNavigateSummarizesTheAbandonedBranch(t *testing.T) {
	ctx := context.Background()
	var got []core.Message
	actor, _ := newTestActor(t, ActorDeps{
		BranchSummary: func(_ context.Context, abandoned []core.Message) (string, core.TokenUsage, error) {
			got = abandoned
			return "tried the migration; it failed on a locked file", core.TokenUsage{InputTokens: 90}, nil
		},
	})
	first := appendMessage(t, actor, core.RoleUser, "one")
	appendMessage(t, actor, core.RoleAssistant, "answer one")

	if err := actor.Navigate(ctx, first, NavigateOptions{Summarize: true}); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if len(got) != 1 || textOf(got[0]) != "answer one" {
		t.Fatalf("abandoned = %v", got)
	}
	var summary string
	for _, m := range actor.Snapshot().Messages {
		if text := textOf(m); strings.Contains(text, "<abandoned-branch>") {
			summary = text
		}
	}
	if !strings.Contains(summary, "locked file") {
		t.Fatalf("summary missing from the new branch: %q", summary)
	}
	// The next turn continues after the summary, not before it.
	appendMessage(t, actor, core.RoleAssistant, "answer two")
	msgs := messageTexts(actor.Snapshot())
	if len(msgs) != 3 || msgs[2] != "answer two" {
		t.Fatalf("messages = %v", msgs)
	}
}

// TestNavigateSummaryFailureStillMoves: the summary is bookkeeping for the new
// branch, so a summarizer that fails must not make the move fail. The failed
// call lands in the usage ledger instead.
func TestNavigateSummaryFailureStillMoves(t *testing.T) {
	ctx := context.Background()
	actor, mem := newTestActor(t, ActorDeps{
		BranchSummary: func(context.Context, []core.Message) (string, core.TokenUsage, error) {
			return "", core.TokenUsage{InputTokens: 40}, context.DeadlineExceeded
		},
	})
	first := appendMessage(t, actor, core.RoleUser, "one")
	appendMessage(t, actor, core.RoleAssistant, "answer one")

	if err := actor.Navigate(ctx, first, NavigateOptions{Summarize: true}); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if got := messageTexts(actor.Snapshot()); len(got) != 1 {
		t.Fatalf("messages = %v, want only the target", got)
	}
	events, _ := mem.Read(ctx, actor.ID(), 0, 0)
	found := false
	for _, e := range events {
		if e.Type != core.TypeModelUsage {
			continue
		}
		var data core.ModelUsageData
		if json.Unmarshal(e.Payload, &data) == nil && data.Purpose == "branch-summary" && data.Error != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("the failed summary was not recorded")
	}
}

// TestForkTurnCopiesThroughTheTurn covers the timeline's fork action: the new
// session keeps the chosen turn's question and answer, and the source keeps its
// own history.
func TestForkTurnCopiesThroughTheTurn(t *testing.T) {
	ctx := context.Background()
	actor, _ := newTestActor(t, ActorDeps{})
	appendTurn(t, actor, "first question", "first answer")
	second, _ := appendTurn(t, actor, "second question", "second answer")

	forked, err := actor.ForkTurn(ctx, second)
	if err != nil {
		t.Fatalf("ForkTurn: %v", err)
	}
	defer forked.Close()
	if forked.ID() == actor.ID() {
		t.Fatal("the fork reused the source session")
	}
	got := messageTexts(forked.Snapshot())
	if len(got) != 4 || got[2] != "second question" || got[3] != "second answer" {
		t.Fatalf("fork messages = %v", got)
	}
	if source := messageTexts(actor.Snapshot()); len(source) != 4 {
		t.Fatalf("source messages = %v", source)
	}
}

// TestNavigateWakesSubscribers: a reader already caught up must see a leaf move
// as a batch, or the timeline keeps showing the abandoned branch.
func TestNavigateWakesSubscribers(t *testing.T) {
	actor, _ := newTestActor(t, ActorDeps{})
	first := appendMessage(t, actor, core.RoleUser, "one")
	appendMessage(t, actor, core.RoleAssistant, "answer one")

	sub := actor.Subscribe(SubOptions{From: actor.Seq()})
	defer sub.Close()
	if err := actor.Navigate(context.Background(), first, NavigateOptions{}); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	batch, err := sub.Next(ctx)
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if len(batch.Events) == 0 || batch.Events[0].Type != core.TypeBranchMoved {
		t.Fatalf("batch = %+v", batch.Events)
	}
}
