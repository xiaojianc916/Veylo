package models_test

import (
	"context"
	"path/filepath"
	"testing"

	"poietica/internal/base/db"
	"poietica/internal/base/secret"
	"poietica/internal/features/models"
)

type legacy struct{ profiles []models.LegacyProfile }

func (l legacy) LegacyProfiles() []models.LegacyProfile { return l.profiles }

func setup(t *testing.T, src models.LegacySource) *models.Module {
	t.Helper()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path:       filepath.Join(t.TempDir(), "m.db"),
		Migrations: models.Migrations(),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	secrets, err := secret.Open(secret.Options{Dir: t.TempDir(), Keychain: secret.NewMemoryBackend()})
	if err != nil {
		t.Fatalf("secrets: %v", err)
	}
	m := models.New(models.Deps{DB: h.DB, Secrets: secrets, Legacy: src})
	if err := m.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return m
}

func legacyProfiles() legacy {
	return legacy{profiles: []models.LegacyProfile{
		{
			ID: "p1", Name: "Main OpenAI", Kind: "openai", BaseURL: "https://api.example.com/v1",
			Model: "gpt-x", APIKey: "dummy-key-1", MaxTokens: 8192, Temperature: 0.4,
			Efforts: []string{"low", "high"}, DefaultEffort: "high", Active: true,
		},
		{ID: "p2", Name: "Claude", Kind: "anthropic", Model: "claude-x", APIKey: "dummy-key-2"},
	}}
}

func TestSyncImportsProfilesAndSecrets(t *testing.T) {
	m := setup(t, legacyProfiles())
	ctx := context.Background()
	profiles, err := m.Profiles(ctx)
	if err != nil {
		t.Fatalf("Profiles: %v", err)
	}
	if len(profiles) != 2 {
		t.Fatalf("profiles = %d", len(profiles))
	}
	var main models.Profile
	for _, p := range profiles {
		if p.ID == "p1" {
			main = p
		}
	}
	if main.Family != "openai-chat" || main.MaxOutput != 8192 || main.Temperature != 0.4 {
		t.Fatalf("main = %+v", main)
	}
	if len(main.ReasoningLevels) != 2 || main.DefaultReasoning != "high" {
		t.Fatalf("reasoning = %+v", main)
	}
	if main.SecretRef != "secret://model/p1" {
		t.Fatalf("secret ref = %q", main.SecretRef)
	}
	active, err := m.Active(ctx)
	if err != nil || active.ID != "p1" {
		t.Fatalf("active = %+v, %v", active, err)
	}
	if cached, id := m.Cached(); len(cached) != 2 || id != "p1" {
		t.Fatalf("cached = %d, %q", len(cached), id)
	}
}

func TestSetActiveAndRoles(t *testing.T) {
	m := setup(t, legacyProfiles())
	ctx := context.Background()
	if err := m.SetActive(ctx, "p2"); err != nil {
		t.Fatalf("SetActive: %v", err)
	}
	active, _ := m.Active(ctx)
	if active.ID != "p2" {
		t.Fatalf("active = %s", active.ID)
	}
	if err := m.SetRole(ctx, models.RoleCompact, "p2"); err != nil {
		t.Fatalf("SetRole: %v", err)
	}
	p, err := m.Resolve(ctx, models.RoleCompact)
	if err != nil || p.ID != "p2" {
		t.Fatalf("compact = %+v, %v", p, err)
	}
	if err := m.SetRole(ctx, "bogus", "p2"); err == nil {
		t.Fatal("unknown role accepted")
	}
	if err := m.SetActive(ctx, "missing"); err == nil {
		t.Fatal("missing profile made active")
	}
}

func TestProviderFactories(t *testing.T) {
	m := setup(t, legacyProfiles())
	ctx := context.Background()
	openaiProvider, info, err := m.Provider(ctx, "p1")
	if err != nil {
		t.Fatalf("Provider p1: %v", err)
	}
	if openaiProvider.Family() != "openai-chat" || info.Caps.Tools != true {
		t.Fatalf("openai provider = %v, %+v", openaiProvider.Family(), info)
	}
	claudeProvider, info, err := m.Provider(ctx, "p2")
	if err != nil {
		t.Fatalf("Provider p2: %v", err)
	}
	if claudeProvider.Family() != "anthropic" || info.ID != "claude-x" {
		t.Fatalf("anthropic provider = %v, %+v", claudeProvider.Family(), info)
	}
}

func TestProviderWithoutKeyFails(t *testing.T) {
	m := setup(t, legacy{profiles: []models.LegacyProfile{{ID: "p3", Name: "NoKey", Kind: "openai", Model: "m"}}})
	if _, _, err := m.Provider(context.Background(), "p3"); err == nil {
		t.Fatal("provider without a key built")
	}
}

func TestSetAPIKey(t *testing.T) {
	m := setup(t, legacy{profiles: []models.LegacyProfile{{ID: "p4", Name: "Later", Kind: "openai", Model: "m"}}})
	ctx := context.Background()
	if err := m.SetAPIKey(ctx, "p4", "dummy-later-key"); err != nil {
		t.Fatalf("SetAPIKey: %v", err)
	}
	if _, _, err := m.Provider(ctx, "p4"); err != nil {
		t.Fatalf("Provider after SetAPIKey: %v", err)
	}
}
