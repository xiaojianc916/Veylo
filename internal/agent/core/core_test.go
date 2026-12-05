package core

import (
	"testing"
	"time"
)

func TestSchedulerGroupsReadOnlyAndSerializesWrites(t *testing.T) {
	s := Scheduler{}
	calls := []ToolDependency{
		{ToolCallID: "r1", ToolName: "read_file", ReadOnly: true, ConcurrentSafe: true},
		{ToolCallID: "r2", ToolName: "search_files", ReadOnly: true, ConcurrentSafe: true},
		{ToolCallID: "w1", ToolName: "write_file"},
		{ToolCallID: "r3", ToolName: "read_file", ReadOnly: true, ConcurrentSafe: true},
	}
	got, err := s.Schedule(calls)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ParallelGroups) != 3 {
		t.Fatalf("groups = %v", got.ParallelGroups)
	}
	if len(got.ParallelGroups[0]) != 2 || got.ParallelGroups[0][0] != "r1" || got.ParallelGroups[0][1] != "r2" {
		t.Fatalf("first group = %v", got.ParallelGroups[0])
	}
	if len(got.ParallelGroups[1]) != 1 || got.ParallelGroups[1][0] != "w1" {
		t.Fatalf("write group = %v", got.ParallelGroups[1])
	}
	if len(got.ParallelGroups[2]) != 1 || got.ParallelGroups[2][0] != "r3" {
		t.Fatalf("last group = %v", got.ParallelGroups[2])
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSchedulerRespectsDependencies(t *testing.T) {
	got, err := (Scheduler{}).Schedule([]ToolDependency{
		{ToolCallID: "b", ToolName: "write_file", DependsOn: []string{"a"}},
		{ToolCallID: "a", ToolName: "read_file", ReadOnly: true, ConcurrentSafe: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ExecutionOrder[0] != "a" || got.ExecutionOrder[1] != "b" {
		t.Fatalf("order = %v", got.ExecutionOrder)
	}
}

func TestSchedulerRejectsCycle(t *testing.T) {
	_, err := (Scheduler{}).Schedule([]ToolDependency{
		{ToolCallID: "a", DependsOn: []string{"b"}},
		{ToolCallID: "b", DependsOn: []string{"a"}},
	})
	if err == nil {
		t.Fatal("expected a cycle error")
	}
}

func TestTurnMachinePhases(t *testing.T) {
	m := NewTurnMachine("sess", 1, "hi", NewTraceID())
	if m.Phase() != PhaseIdle {
		t.Fatalf("phase = %s", m.Phase())
	}
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	if err := m.StartModelRequest("m", 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := m.Streaming(); err != nil {
		t.Fatal(err)
	}
	m.AddStreamingContent("hello")
	if err := m.ScheduleTools([]ToolCallState{{ID: "t1", Name: "read_file"}}, ToolScheduleState{}); err != nil {
		t.Fatal(err)
	}
	if err := m.StartToolExecution(); err != nil {
		t.Fatal(err)
	}
	m.CompleteTool("t1", ToolResultState{Success: true, Content: "ok"})
	if err := m.AggregateResults(); err != nil {
		t.Fatal(err)
	}
	if err := m.StartModelRequest("m", 2, 0); err != nil {
		t.Fatal(err)
	}
	if err := m.Complete("done", ResultSuccess); err != nil {
		t.Fatal(err)
	}
	if !m.IsComplete() || m.State().FinalResponse != "done" {
		t.Fatalf("state = %+v", m.State())
	}
}

func TestTurnMachineRejectsInvalidTransition(t *testing.T) {
	m := NewTurnMachine("sess", 1, "hi", NewTraceID())
	if err := m.AggregateResults(); err == nil {
		t.Fatal("expected invalid transition")
	}
}

func TestReducerFoldsTurnAndTools(t *testing.T) {
	trace := NewTraceID()
	events := []Event{
		NewEvent("s1", "", trace, EventSessionCreated, SessionPayload{Mode: "build", ContextWindow: 100000}),
		NewEvent("s1", "turn1", trace, EventTurnStarted, TurnStartedPayload{TurnNumber: 1, Input: "hi"}),
		NewEvent("s1", "turn1", trace, EventToolScheduled, ToolScheduledPayload{ToolCallID: "t1", ToolName: "read_file", CanRunParallel: true}),
		NewEvent("s1", "turn1", trace, EventToolStarted, ToolStartedPayload{ToolCallID: "t1", ToolName: "read_file"}),
		NewEvent("s1", "turn1", trace, EventPermissionRequested, PermissionRequestedPayload{RequestID: "p1", ToolCallID: "t1", ToolName: "read_file", RiskLevel: "low"}),
		NewEvent("s1", "turn1", trace, EventPermissionResolved, PermissionResolvedPayload{RequestID: "p1", ToolCallID: "t1", Decision: "allow"}),
		NewEvent("s1", "turn1", trace, EventToolResult, ToolResultPayload{ToolCallID: "t1", ToolName: "read_file", Success: true}),
		NewEvent("s1", "turn1", trace, EventModelComplete, ModelCompletePayload{InputToken: 10, OutputToken: 5}),
		NewEvent("s1", "turn1", trace, EventTurnComplete, TurnCompletePayload{Response: "ok", TokenCount: 15}),
	}
	events[0].Timestamp = time.Now()
	p := (Reducer{}).Reduce(events)
	if p.ID != "s1" || p.Mode != "build" || p.ContextWindow != 100000 {
		t.Fatalf("projection = %+v", p)
	}
	if p.TurnCount != 1 || p.Status != StatusIdle || p.TotalTokenCount != 30 {
		t.Fatalf("projection = %+v", p)
	}
	if len(p.PendingPermissions) != 0 || len(p.ActiveToolCalls) != 0 {
		t.Fatalf("projection = %+v", p)
	}
}
