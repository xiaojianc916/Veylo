// Package usage records token usage per finished turn and aggregates it for the
// usage page and the status bar. Rows are keyed by (thread, turn), so a replayed
// turn or a repeated backfill never double-counts.
package usage

import (
	"context"
	"embed"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/contract"
	"veylo/internal/features/usage/view"
	"veylo/internal/workbench"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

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

type Record struct {
	Thread contract.ThreadID
	Turn   string
	Model  string
	Status string
	Usage  contract.TokenUsage
	At     time.Time
}

// TurnSource supplies all finished turns from the event log, for backfill.
type TurnSource interface {
	UsageEvents(ctx context.Context) ([]contract.TurnFinished, error)
}

// PriceSource prices a model; nil prices leave cost at zero.
type PriceSource interface {
	Price(model string) (contract.Pricing, bool)
}

type Deps struct {
	DB     *db.DB
	Bus    *bus.Bus
	Turns  TurnSource
	Prices PriceSource
	// OnChanged runs after a turn is recorded, so the UI can refresh.
	OnChanged func()
	// Post hands a function to the UI thread. A recorded turn publishes the
	// day's new total through it, because signals are written there alone.
	Post func(func())
	// OnOpenUsage opens the usage page from the status badge.
	OnOpenUsage func()
}

type Module struct {
	deps Deps

	mu       sync.Mutex
	today    contract.TokenUsage
	hasToday bool
	cancel   context.CancelFunc

	// todaySig is the total the status badge follows; the UI thread writes it.
	todaySig *ui.Signal[contract.TokenUsage]
}

func New(deps Deps) *Module {
	return &Module{deps: deps, todaySig: ui.NewSignal(contract.TokenUsage{})}
}

func (m *Module) Name() string { return "usage" }

func (m *Module) Migrations() []db.Migration { return Migrations() }

// TodaySignal is the live total the status bar shows. Write it on the UI
// thread; the module does so through Deps.Post.
func (m *Module) TodaySignal() *ui.Signal[contract.TokenUsage] { return m.todaySig }

func (m *Module) Contribute(r *workbench.Registry) {
	_ = r.Add(workbench.Contribution{
		ID: "usage.today", Slot: contract.SlotStatusbarItem,
		Group: contract.GroupTrailing, Rank: 30, Source: workbench.Builtin,
		Render: func(sc workbench.SlotContext) ui.Element {
			v := &view.StatusBadge{Tokens: m.todaySig, OnClick: m.deps.OnOpenUsage}
			return v.View()
		},
	})
}

// publishToday makes the badge follow the cached total. record runs on a
// goroutine, so it posts the write to the UI thread.
func (m *Module) publishToday() {
	m.mu.Lock()
	today := m.today
	m.mu.Unlock()
	if m.deps.Post == nil {
		return
	}
	m.deps.Post(func() { m.todaySig.Set(today) })
}

// Start backfills from the event log and subscribes to new turns.
func (m *Module) Start(ctx context.Context) error {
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
		// Start runs before the window shows, on the app's own goroutine, so
		// the badge's signal takes its first value here.
		m.todaySig.Set(today)
	}
	return nil
}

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
