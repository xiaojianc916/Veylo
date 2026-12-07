package session

import (
	"context"
	"testing"
	"time"

	"veylo/internal/agent/core"
	agentstore "veylo/internal/agent/store"
)

type fakeRewinder struct {
	plan    RestorePlan
	restore RestoreResult
	keep    map[string]bool
	turn    core.TurnID
}

func (f *fakeRewinder) PlanRestore(_ context.Context, turn core.TurnID) (RestorePlan, error) {
	f.turn = turn
	p := f.plan
	p.Turn = turn
	return p, nil
}

func (f *fakeRewinder) Restore(_ context.Context, turn core.TurnID, keep map[string]bool) (RestoreResult, error) {
	f.turn = turn
	f.keep = keep
	return f.restore, nil
}

func TestActorRewindRecordsEvent(t *testing.T) {
	log := agentstore.NewMemory()
	rw := &fakeRewinder{
		plan:    RestorePlan{Exact: []RestoreFile{{Path: "a.txt", Existed: true}}, Irreversible: []string{"network requests"}},
		restore: RestoreResult{Restored: []string{"a.txt"}},
	}
	a, err := NewActor(context.Background(), ActorDeps{Log: log, Rewinder: rw}, core.NewSessionID())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	turn := core.NewTurnID()
	plan, err := a.PlanRestore(context.Background(), turn)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Exact) != 1 || plan.Exact[0].Path != "a.txt" || plan.Irreversible[0] != "network requests" {
		t.Fatalf("plan = %+v", plan)
	}
	res, err := a.Rewind(context.Background(), turn, map[string]bool{"b.txt": true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Restored) != 1 || !rw.keep["b.txt"] {
		t.Fatalf("result = %+v, keep = %v", res, rw.keep)
	}
	events, err := log.Read(context.Background(), a.ID(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Type != core.TypeChangeRestored || last.Turn != turn {
		t.Fatalf("last event = %+v", last)
	}
}

func TestActorIdleClose(t *testing.T) {
	a, err := NewActor(context.Background(), ActorDeps{
		Log: agentstore.NewMemory(), IdleTimeout: 20 * time.Millisecond,
	}, core.NewSessionID())
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !a.Closed() {
		time.Sleep(5 * time.Millisecond)
	}
	if !a.Closed() {
		t.Fatal("idle session was not reclaimed")
	}
}
