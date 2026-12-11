package usage_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/contract"
	"veylo/internal/features/usage"
)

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

// totals sums the ledger's days, the readings the usage page derives.
func totals(ledger usage.Ledger) (calls, input, output int, cost float64) {
	for _, day := range ledger.Daily {
		calls += day.Calls
		input += day.Input
		output += day.Output
		cost += day.Cost
	}
	return calls, input, output, cost
}

func TestBackfillsTurns(t *testing.T) {
	now := time.Now()
	m, _ := setup(t, usage.Deps{
		Turns: turns{events: []contract.TurnFinished{{
			Thread: "t2", Turn: "turn-1", Status: contract.TurnCompleted,
			Usage: contract.TokenUsage{InputTokens: 100, OutputTokens: 50}, Model: "priced", At: now,
		}}},
		Prices: prices{},
	})
	ledger, err := m.Ledger(context.Background(), 30)
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	calls, input, output, cost := totals(ledger)
	if calls != 1 || input != 100 || output != 50 {
		t.Fatalf("ledger = %+v", ledger)
	}
	// One priced turn: 100 input * 1/M + 50 output * 2/M.
	if cost != 0.0002 {
		t.Fatalf("cost = %v", cost)
	}
	if len(ledger.Daily) != 1 || len(ledger.ModelDays) != 1 {
		t.Fatalf("ledger rows = %+v", ledger)
	}
	u, calls, err := m.ThreadSummary(context.Background(), "t2")
	if err != nil || calls != 1 || u.InputTokens != 100 {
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
		ledger, err := m.Ledger(ctx, 30)
		if err != nil {
			t.Fatalf("Ledger: %v", err)
		}
		if calls, _, _, _ := totals(ledger); calls == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	ledger, err := m.Ledger(ctx, 30)
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	calls, input, _, _ := totals(ledger)
	if calls != 1 || input != 1000 {
		t.Fatalf("ledger = %+v", ledger)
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

func TestLedgerEmpty(t *testing.T) {
	m, _ := setup(t, usage.Deps{})
	ledger, err := m.Ledger(context.Background(), 7)
	if err != nil || len(ledger.Daily) != 0 || len(ledger.ModelDays) != 0 {
		t.Fatalf("ledger = %+v, %v", ledger, err)
	}
}

// TestLedgerReadsDaysModelsAndThreads checks the raw book the usage page
// aggregates: per-day totals, per-day per-model tokens, and the days each
// thread was active (a thread active on two days is two rows, not one).
func TestLedgerReadsDaysModelsAndThreads(t *testing.T) {
	now := time.Now()
	m, _ := setup(t, usage.Deps{
		Turns: turns{events: []contract.TurnFinished{
			{Thread: "t1", Turn: "turn-1", Status: contract.TurnCompleted, Model: "a",
				Usage: contract.TokenUsage{InputTokens: 100, OutputTokens: 10}, At: now.AddDate(0, 0, -1)},
			{Thread: "t1", Turn: "turn-2", Status: contract.TurnCompleted, Model: "a",
				Usage: contract.TokenUsage{InputTokens: 200, OutputTokens: 20}, At: now},
			{Thread: "t2", Turn: "turn-3", Status: contract.TurnCompleted, Model: "b",
				Usage: contract.TokenUsage{InputTokens: 300, OutputTokens: 30}, At: now},
		}},
	})
	ledger, err := m.Ledger(context.Background(), 7)
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	if len(ledger.Daily) != 2 {
		t.Fatalf("daily = %+v", ledger.Daily)
	}
	if got := ledger.Daily[1]; got.Day != now.Format("2006-01-02") || got.Input != 500 || got.Output != 50 || got.Calls != 2 {
		t.Fatalf("today row = %+v", got)
	}
	if len(ledger.ModelDays) != 3 {
		t.Fatalf("model days = %+v", ledger.ModelDays)
	}
	if len(ledger.ThreadDays) != 3 {
		t.Fatalf("thread days = %+v", ledger.ThreadDays)
	}
	seen := map[string]string{}
	for _, row := range ledger.ThreadDays {
		seen[row.Thread+"@"+row.Day] = row.Thread
	}
	if len(seen) != 3 {
		t.Fatalf("thread days are not distinct: %+v", ledger.ThreadDays)
	}
}
