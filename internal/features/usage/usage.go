// Package usage records token usage per finished turn, aggregates it for the
// usage page and the status bar, and imports the pre-refactor usage rows once.
//
// Rows are keyed by (thread, turn), so a replayed turn or a repeated backfill
// never double-counts. The feature listens to contract.TurnFinished on the bus
// and reads history through a consumer-defined source; it never touches the
// conversation tables.
package usage

import (
	"context"
	"embed"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/base/bus"
	"poietica/internal/base/db"
	"poietica/internal/contract"
	"poietica/internal/features/usage/view"
	"poietica/internal/workbench"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migrations returns this module's tables.
func Migrations() []db.Migration {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		panic(err)
	}
	var out []db.Migration
	for _, e := range entries {
		data, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			panic(err)
		}
		out = append(out, db.Migration{
			Module: "usage", Version: len(out) + 1, Name: e.Name(), SQL: string(data),
		})
	}
	return out
}

// Record is one finished turn's usage.
type Record struct {
	Thread contract.ThreadID
	Turn   string
	Model  string
	Status string
	Usage  contract.TokenUsage
	At     time.Time
}

// LegacyRecord is a row from the pre-refactor usage table.
type LegacyRecord struct {
	ID     string
	Thread string
	Model  string
	Usage  contract.TokenUsage
	At     time.Time
}

// LegacySource supplies old usage rows once.
type LegacySource interface {
	LegacyUsage() []LegacyRecord
}

// TurnSource supplies all finished turns from the event log, for backfill.
type TurnSource interface {
	UsageEvents(ctx context.Context) ([]contract.TurnFinished, error)
}

// PriceSource prices a model; nil prices leave cost at zero.
type PriceSource interface {
	Price(model string) (contract.Pricing, bool)
}

// Deps are the module's collaborators.
type Deps struct {
	DB     *db.DB
	Bus    *bus.Bus
	Legacy LegacySource
	Turns  TurnSource
	Prices PriceSource
	// OnChanged runs after a turn is recorded, so the UI can refresh.
	OnChanged func()
	// OnOpenUsage opens the usage page from the status badge.
	OnOpenUsage func()
}

// Module owns usage rows.
type Module struct {
	deps Deps

	mu       sync.Mutex
	today    contract.TokenUsage
	hasToday bool
	cancel   context.CancelFunc
}

// New returns the module.
func New(deps Deps) *Module { return &Module{deps: deps} }

// Name implements the module contract.
func (m *Module) Name() string { return "usage" }

// Migrations implements the module contract.
func (m *Module) Migrations() []db.Migration { return Migrations() }

// Contribute adds the status bar badge. The workbench shell renders it; the
// legacy shell asks the module directly in its footer.
func (m *Module) Contribute(r *workbench.Registry) {
	_ = r.Add(workbench.Contribution{
		ID: "usage.today", Slot: contract.SlotStatusbarItem,
		Group: contract.GroupTrailing, Rank: 30, Source: workbench.Builtin,
		Render: func(c *ui.Context, sc workbench.SlotContext) ui.Element {
			today, _ := m.TodayCached()
			v := &view.StatusBadge{Tokens: today, OnClick: m.deps.OnOpenUsage}
			return v.View(c)
		},
	})
}

// Start imports legacy rows, backfills from the turn source and subscribes to
// new turns.
func (m *Module) Start(ctx context.Context) error {
	if m.deps.Legacy != nil {
		for _, row := range m.deps.Legacy.LegacyUsage() {
			_ = m.record(ctx, Record{
				Thread: contract.ThreadID(row.Thread), Turn: "legacy:" + row.ID,
				Model: row.Model, Status: "completed", Usage: row.Usage, At: row.At,
			})
		}
	}
	if m.deps.Turns != nil {
		if events, err := m.deps.Turns.UsageEvents(ctx); err == nil {
			for _, ev := range events {
				_ = m.record(ctx, Record{
					Thread: ev.Thread, Turn: ev.Turn, Model: ev.Model,
					Status: string(ev.Status), Usage: ev.Usage, At: ev.At,
				})
			}
		}
	}
	if m.deps.Bus != nil {
		subCtx, cancel := context.WithCancel(context.Background())
		m.mu.Lock()
		m.cancel = cancel
		m.mu.Unlock()
		sub := bus.Subscribe[contract.TurnFinished](m.deps.Bus, bus.Policy[contract.TurnFinished]{
			Buffer:   128,
			Overflow: bus.Coalesce,
			Key:      func(ev contract.TurnFinished) any { return string(ev.Thread) + "/" + ev.Turn },
		})
		go func() {
			defer sub.Close()
			for {
				select {
				case <-subCtx.Done():
					return
				case ev, ok := <-sub.Events():
					if !ok {
						return
					}
					_ = m.record(subCtx, Record{
						Thread: ev.Thread, Turn: ev.Turn, Model: ev.Model,
						Status: string(ev.Status), Usage: ev.Usage, At: ev.At,
					})
				}
			}
		}()
	}
	today, err := m.Today(ctx)
	if err == nil {
		m.mu.Lock()
		m.today = today
		m.hasToday = true
		m.mu.Unlock()
	}
	return nil
}

// Stop unsubscribes.
func (m *Module) Stop(context.Context) error {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// TodayCached returns the cached token total since local midnight.
func (m *Module) TodayCached() (contract.TokenUsage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.today, m.hasToday
}
