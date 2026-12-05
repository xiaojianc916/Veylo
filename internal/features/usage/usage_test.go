package usage_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"poietica/internal/base/bus"
	"poietica/internal/base/db"
	"poietica/internal/contract"
	"poietica/internal/features/usage"
)

type legacy struct{ rows []usage.LegacyRecord }

func (l legacy) LegacyUsage() []usage.LegacyRecord { return l.rows }

type turns struct{ events []contract.TurnFinished }

func (t turns) UsageEvents(context.Context) ([]contract.TurnFinished, error) { return t.events, nil }

type prices struct{}

func (prices) Price(model string) (contract.Pricing, bool) {
	if model == "priced" {
		return contract.Pricing{InputPerMTok: 1, OutputPerMTok: 2}, true
	}
	return contract.Pricing{}, false
}

func setup(t *testing.T, deps usage.Deps) (*usage.Module, *bus.Bus) {
	t.Helper()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(t.TempDir(), "u.db"), Migrations: usage.Migrations(),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	b := bus.New()
	t.Cleanup(b.Close)
	if deps.DB == nil {
		deps.DB = h.DB
	}
	if deps.Bus == nil {
		deps.Bus = b
	}
	m := usage.New(deps)
	if err := m.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = m.Stop(context.Background()) })
	return m, b
}

func TestImportsLegacyAndBackfillsTurns(t *testing.T) {
	now := time.Now()
	m, _ := setup(t, usage.Deps{
		Legacy: legacy{rows: []usage.LegacyRecord{
			{ID: "l1", Thread: "t1", Model: "old", Usage: contract.TokenUsage{InputTokens: 10, OutputTokens: 5}, At: now.Add(-time.Hour)},
			{ID: "l2", Thread: "t1", Model: "old", Usage: contract.TokenUsage{InputTokens: 7, OutputTokens: 3}, At: now.Add(-30 * time.Minute)},
		}},
		Turns: turns{events: []contract.TurnFinished{{
			Thread: "t2", Turn: "turn-1", Status: contract.TurnCompleted,
			Usage: contract.TokenUsage{InputTokens: 100, OutputTokens: 50}, Model: "priced", At: now,
		}}},
		Prices: prices{},
	})
	sum, err := m.Summary(context.Background(), 30)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.Calls != 3 || sum.Input != 117 || sum.Output != 58 {
		t.Fatalf("summary = %+v", sum)
	}
	// One priced turn: 100 input * 1/M + 50 output * 2/M.
	if sum.Cost != 0.0002 {
		t.Fatalf("cost = %v", sum.Cost)
	}
	if len(sum.ByDay) != 1 || len(sum.ByModel) < 1 {
		t.Fatalf("summary rows = %+v", sum)
	}
	u, calls, err := m.ThreadSummary(context.Background(), "t1")
	if err != nil || calls != 2 || u.InputTokens != 17 {
		t.Fatalf("thread summary = %+v, %d, %v", u, calls, err)
	}
}

func TestLiveTurnIsRecordedOnce(t *testing.T) {
	var changed int
	m, b := setup(t, usage.Deps{OnChanged: func() { changed++ }})
	ctx := context.Background()
	ev := contract.TurnFinished{
		Thread: "t1", Turn: "turn-x", Status: contract.TurnCompleted,
		Usage: contract.TokenUsage{InputTokens: 1000, OutputTokens: 200}, Model: "m", At: time.Now(),
	}
	bus.Publish(b, ev)
	bus.Publish(b, ev) // a replay must not double-count
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		sum, _ := m.Summary(ctx, 30)
		if sum.Calls == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	sum, _ := m.Summary(ctx, 30)
	if sum.Calls != 1 || sum.Input != 1000 {
		t.Fatalf("summary = %+v", sum)
	}
	if changed == 0 {
		t.Fatal("OnChanged was not called")
	}
	today, ok := m.TodayCached()
	if !ok || today.InputTokens != 1000 {
		t.Fatalf("today = %+v, %v", today, ok)
	}
	if got, _ := m.Today(ctx); got.InputTokens != 1000 {
		t.Fatalf("Today = %+v", got)
	}
}

func TestSummaryEmpty(t *testing.T) {
	m, _ := setup(t, usage.Deps{})
	sum, err := m.Summary(context.Background(), 7)
	if err != nil || sum.Calls != 0 {
		t.Fatalf("summary = %+v, %v", sum, err)
	}
}
