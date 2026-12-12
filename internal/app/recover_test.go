package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/features/conversation"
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
	if err := log.Append(ctx, parent, core.Chain([]core.SessionEvent{{
		Session: parent, Type: core.TypeSubagentSpawned, At: time.Now(), Payload: spawned,
	}})); err != nil {
		t.Fatal(err)
	}
	if err := log.Append(ctx, child, core.Chain([]core.SessionEvent{{
		Session: child, Type: core.TypeTurnStarted, Turn: "turn-1", At: time.Now(), Payload: []byte(`{}`),
	}})); err != nil {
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

func TestBackgroundReportIsDeliveredAsEvent(t *testing.T) {
	a := newTestApp(t)
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return &chatProvider{}, llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	parent := core.SessionID("parent-report")
	a.appendParentReport(context.Background(), parent, core.SubagentReportData{
		Child: "child-1", Agent: "Explore", Status: "completed", Report: "done",
	})
	events, err := conversation.NewEventLog(a.convDB.DB).Read(context.Background(), parent, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range events {
		if e.Type == core.TypeSubagentReport {
			var data core.SubagentReportData
			if json.Unmarshal(e.Payload, &data) == nil {
				found = data.Agent == "Explore" && data.Report == "done"
			}
		}
	}
	if !found {
		t.Fatalf("events = %v", eventTypes(events))
	}
}
