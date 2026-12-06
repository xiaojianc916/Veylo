package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/llm"
	"poietica/internal/features/conversation"
)

func TestRecoverChildrenRepairsInterruptedSubagents(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()
	log := conversation.NewEventLog(a.convDB.DB)
	parent := core.SessionID("parent-1")
	child := core.SessionID("child-1")

	spawned, _ := json.Marshal(core.SubagentSpawnedData{
		Child: child, Agent: "Explore", Workspace: "/tmp/ws", Mode: "plan",
	})
	if err := log.Append(ctx, parent, []core.SessionEvent{{
		Session: parent, Seq: 1, Type: core.TypeSubagentSpawned, At: time.Now(), Payload: spawned,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := log.Append(ctx, child, []core.SessionEvent{{
		Session: child, Seq: 1, Type: core.TypeTurnStarted, Turn: "turn-1", At: time.Now(), Payload: []byte(`{}`),
	}}); err != nil {
		t.Fatal(err)
	}

	a.recoverChildren(ctx)

	childEvents, err := log.Read(ctx, child, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	ended, recovered := false, false
	for _, e := range childEvents {
		switch e.Type {
		case core.TypeTurnEnded:
			ended = true
		case core.TypeRecoveryApplied:
			recovered = true
		}
	}
	if !ended || !recovered {
		t.Fatalf("child events = %v", eventTypes(childEvents))
	}

	parentEvents, err := log.Read(ctx, parent, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	finished := 0
	for _, e := range parentEvents {
		if e.Type == core.TypeSubagentFinished {
			var data core.SubagentFinishedData
			if json.Unmarshal(e.Payload, &data) == nil && data.Child == child && data.Status == "interrupted" {
				finished++
			}
		}
	}
	if finished != 1 {
		t.Fatalf("finished events = %d, parent events = %v", finished, eventTypes(parentEvents))
	}

	// A second startup does not repeat the repair.
	a.recoverChildren(ctx)
	parentEvents, _ = log.Read(ctx, parent, 0, 0)
	finished = 0
	for _, e := range parentEvents {
		if e.Type == core.TypeSubagentFinished {
			finished++
		}
	}
	if finished != 1 {
		t.Fatalf("finished after second scan = %d", finished)
	}
}

func eventTypes(events []core.SessionEvent) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, string(e.Type))
	}
	return out
}

func TestBackgroundReportIsDeliveredAsReminder(t *testing.T) {
	a := newTestApp(t)
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return &chatProvider{}, llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	parent := core.SessionID("parent-reminder")
	a.appendParentReminder(context.Background(), parent, "Background subagent \"Explore\" finished")
	events, err := conversation.NewEventLog(a.convDB.DB).Read(context.Background(), parent, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range events {
		if e.Type == core.TypeMessageReminder {
			var data core.MessageData
			if json.Unmarshal(e.Payload, &data) == nil {
				found = strings.Contains(data.Message.Parts[0].Text, "Explore")
			}
		}
	}
	if !found {
		t.Fatalf("events = %v", eventTypes(events))
	}
}
