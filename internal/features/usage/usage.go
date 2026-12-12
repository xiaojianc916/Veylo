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

type TurnSource interface {
	UsageEvents(ctx context.Context) ([]contract.TurnFinished, error)
}

type PriceSource interface {
	Price(model string) (contract.Pricing, bool)
}

type Deps struct {
	DB          *db.DB
	Bus         *bus.Bus
	Turns       TurnSource
	Prices      PriceSource
	OnChanged   func()
	Post        func(func())
	OnOpenUsage func()
}

type Module struct {
	deps Deps

	mu       sync.Mutex
	today    contract.TokenUsage
	hasToday bool
	cancel   context.CancelFunc

	todaySig *ui.Signal[contract.TokenUsage]
}

func New(deps Deps) *Module {
	return &Module{deps: deps, todaySig: ui.NewSignal(contract.TokenUsage{})}
}

func (m *Module) Name() string { return "usage" }

func (m *Module) Migrations() []db.Migration { return Migrations() }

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

func (m *Module) publishToday() {
	m.mu.Lock()
	today := m.today
	m.mu.Unlock()
	if m.deps.Post == nil {
		return
	}
	m.deps.Post(func() { m.todaySig.Set(today) })
}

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

func (m *Module) TodayCached() (contract.TokenUsage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.today, m.hasToday
}
