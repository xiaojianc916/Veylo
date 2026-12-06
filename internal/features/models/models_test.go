package models_test

import (
	"context"
	"path/filepath"
	"testing"

	"veylo/internal/base/db"
	"veylo/internal/base/secret"
	"veylo/internal/features/models"
)

func setup(t *testing.T) *models.Module {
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
	m := models.New(models.Deps{DB: h.DB, Secrets: secrets})
	if err := m.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return m
}

func saveProfile(t *testing.T, m *models.Module, profile models.Profile, key string) {
	t.Helper()
	if err := m.Save(context.Background(), profile); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if key != "" {
		if err := m.SetAPIKey(context.Background(), profile.ID, key); err != nil {
			t.Fatalf("SetAPIKey: %v", err)
		}
	}
}

func TestDefaultProfileAndRoles(t *testing.T) {
	m := setup(t)
	profiles, err := m.Profiles(context.Background())
	if err != nil || len(profiles) != 1 {
		t.Fatalf("profiles = %+v, %v", profiles, err)
	}
	active, err := m.Active(context.Background())
	if err != nil || active.ID != profiles[0].ID {
		t.Fatalf("active = %+v, %v", active, err)
	}
	if err := m.SetRole(context.Background(), models.RoleFast, profiles[0].ID); err != nil {
		t.Fatal(err)
	}
	roles, err := m.Roles(context.Background())
	if err != nil || roles[models.RoleFast] != profiles[0].ID {
		t.Fatalf("roles = %+v, %v", roles, err)
	}
}

func TestProfilesAndProviders(t *testing.T) {
	m := setup(t)
	ctx := context.Background()
	saveProfile(t, m, models.Profile{
		ID: "p1", Name: "Main OpenAI", Family: "openai-chat", BaseURL: "https://api.example.com/v1",
		Model: "gpt-x", ContextWindow: 128000, MaxOutput: 8192, Temperature: 0.4,
		ReasoningLevels: []string{"low", "high"}, DefaultReasoning: "high",
	}, "sk-main")
	saveProfile(t, m, models.Profile{
		ID: "p2", Name: "Claude", Family: "anthropic", Model: "claude-x",
		ContextWindow: 200000, MaxOutput: 4096, Temperature: 0.7,
	}, "sk-claude")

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
	m := setup(t)
	if err := m.Save(context.Background(), models.Profile{
		ID: "p3", Name: "NoKey", Family: "openai-chat", Model: "m", ContextWindow: 1000, MaxOutput: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Provider(context.Background(), "p3"); err == nil {
		t.Fatal("provider without a key built")
	}
}

func TestSetAPIKey(t *testing.T) {
	m := setup(t)
	ctx := context.Background()
	if err := m.Save(ctx, models.Profile{
		ID: "p4", Name: "Later", Family: "openai-chat", Model: "m", ContextWindow: 1000, MaxOutput: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetAPIKey(ctx, "p4", "dummy-later-key"); err != nil {
		t.Fatalf("SetAPIKey: %v", err)
	}
	if _, _, err := m.Provider(ctx, "p4"); err != nil {
		t.Fatalf("Provider after SetAPIKey: %v", err)
	}
}

func TestReasoningEffort(t *testing.T) {
	m := setup(t)
	ctx := context.Background()
	saveProfile(t, m, models.Profile{
		ID: "p5", Name: "Reasoner", Family: "openai-chat", Model: "r",
		ContextWindow: 1000, MaxOutput: 100,
		ReasoningLevels: []string{"none", "low", "high", "max"},
	}, "")
	if err := m.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	profile, err := m.Profile(ctx, "p5")
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if got := profile.EffectiveEffort(); got != "high" {
		t.Fatalf("default effort = %q", got)
	}
	if err := m.SetEffort(ctx, "p5", "max"); err != nil {
		t.Fatalf("SetEffort: %v", err)
	}
	profile, err = m.Profile(ctx, "p5")
	if err != nil || profile.DefaultReasoning != "max" {
		t.Fatalf("stored effort = %q, %v", profile.DefaultReasoning, err)
	}
	if got := m.EffectiveEffortCached("p5"); got != "max" {
		t.Fatalf("cached effort = %q", got)
	}
	if err := m.SetEffort(ctx, "p5", "bogus"); err == nil {
		t.Fatal("unknown effort accepted")
	}
}
