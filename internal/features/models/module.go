package models

import (
	"context"
	"embed"
	"sync"

	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/llm"
	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/base/secret"
	"veylo/internal/contract"
	"veylo/internal/features/models/view"
	"veylo/internal/kit/id"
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
			Module: "models", Version: len(out) + 1, Name: e.Name(), SQL: string(data),
		})
	}
	return out
}

type Deps struct {
	DB      *db.DB
	Secrets *secret.Store
	Bus     *bus.Bus
}

type Module struct {
	deps Deps

	mu       sync.Mutex
	profiles []Profile
	active   string

	// picker is the composer's model menu; its signals are written on the UI
	// thread as the profiles reload.
	picker *view.Picker

	// limiters are the per-profile request budgets shared by every session.
	limMu    sync.Mutex
	limiters map[string]*llm.Limiter

	// factories are the registered adapter families. The built-ins are
	// resolved by providerFactory; a bundled extension adds its own here.
	factoryMu sync.Mutex
	factories map[string]ProviderFactory
}

func New(deps Deps) *Module {
	m := &Module{
		deps: deps, limiters: map[string]*llm.Limiter{},
		factories: map[string]ProviderFactory{},
		picker:    view.NewPicker(),
	}
	m.picker.OnSelect = func(id string) {
		// The choice shows at once; the store write stays off the UI thread and
		// the next reload puts the same value back.
		m.picker.ActiveID.Set(id)
		go func() { _ = m.SetActive(context.Background(), id) }()
	}
	return m
}

func (m *Module) Name() string { return "models" }

func (m *Module) Migrations() []db.Migration { return Migrations() }

// Start seeds a default profile on a fresh database and caches the list.
func (m *Module) Start(ctx context.Context) error {
	if err := m.ensureDefault(ctx); err != nil {
		return err
	}
	return m.Reload(ctx)
}

// ensureDefault gives a fresh database one editable profile, so the composer
// has a target and the settings page explains what is missing instead of
// showing an empty list.
func (m *Module) ensureDefault(ctx context.Context) error {
	profiles, err := m.Profiles(ctx)
	if err != nil || len(profiles) > 0 {
		return err
	}
	profile := Profile{
		ID: string(id.New()), Name: "Demo (offline)", Family: "openai-chat",
		BaseURL: "http://127.0.0.1:1/v1", Model: "veylo-demo",
		ContextWindow: 128000, MaxOutput: 2048, Temperature: 0.7,
	}
	if err := m.Save(ctx, profile); err != nil {
		return err
	}
	return m.SetRole(ctx, RoleMain, profile.ID)
}

func (m *Module) Stop(context.Context) error { return nil }

// Contribute registers the composer's model picker. The picker keeps the
// selection in this module, so the agent resolves the model through the same
// profile the user sees.
func (m *Module) Contribute(r *workbench.Registry) {
	err := r.Add(workbench.Contribution{
		ID: "models.picker", Slot: contract.SlotComposerToolbar,
		Group: contract.GroupTrailing, Rank: 10, When: "thread.active",
		Source: workbench.Builtin,
		Render: func(sc workbench.SlotContext) ui.Element {
			return m.picker.View()
		},
	})
	_ = err
}

func (m *Module) Reload(ctx context.Context) error {
	profiles, err := m.Profiles(ctx)
	if err != nil {
		return err
	}
	active, _ := m.ActiveID(ctx)
	m.mu.Lock()
	m.profiles = profiles
	m.active = active
	m.mu.Unlock()
	m.publishPicker(profiles, active)
	return nil
}

// publishPicker gives the composer's menu what it offers. Reload runs on the
// UI thread, so the write is safe there.
func (m *Module) publishPicker(profiles []Profile, active string) {
	options := make([]view.Option, 0, len(profiles))
	for _, p := range profiles {
		options = append(options, view.Option{ID: p.ID, Name: p.Name, Detail: p.Model, Tools: p.Caps.Tools})
	}
	m.picker.Options.Set(options)
	m.picker.ActiveID.Set(active)
}

// Cached returns the last loaded profiles and active ID, for UI frames that
// must not touch the database.
func (m *Module) Cached() ([]Profile, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Profile(nil), m.profiles...), m.active
}

// EffectiveEffortCached returns a profile's reasoning effort from the cache.
// A turn reads it on its own goroutine, so it never waits on the database.
func (m *Module) EffectiveEffortCached(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.profiles {
		if p.ID == id {
			return p.EffectiveEffort()
		}
	}
	return ""
}

func (m *Module) ActiveCached() (Profile, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.profiles {
		if p.ID == m.active {
			return p, true
		}
	}
	return Profile{}, false
}

// SetActive makes a profile the main role and notifies subscribers.
func (m *Module) SetActive(ctx context.Context, id string) error {
	if _, err := m.Profile(ctx, id); err != nil {
		return err
	}
	if err := m.SetRole(ctx, RoleMain, id); err != nil {
		return err
	}
	m.mu.Lock()
	m.active = id
	m.mu.Unlock()
	if m.deps.Bus != nil {
		p, _ := m.Profile(ctx, id)
		bus.Publish(m.deps.Bus, contract.ModelChanged{Model: p.Ref(RoleMain)})
	}
	return nil
}

func (m *Module) Active(ctx context.Context) (Profile, error) {
	p, err := m.Resolve(ctx, RoleMain)
	if err == nil {
		return p, nil
	}
	// A database without any role falls back to the first profile.
	profiles, lerr := m.Profiles(ctx)
	if lerr != nil {
		return Profile{}, lerr
	}
	if len(profiles) == 0 {
		return Profile{}, err
	}
	return profiles[0], nil
}
