package app

import (
	"testing"

	"poietica/internal/base/secret"
	"poietica/internal/domain"
)

func TestProfileKeysMoveOutOfTheDatabase(t *testing.T) {
	a := newTestApp(t)

	// A profile written by an older build still has the key in its row.
	p, err := a.store.CreateProfile(domain.Profile{
		Name: "Legacy", Kind: domain.ProfileOpenAI, Model: "gpt-4", APIKey: "legacy-key-value",
	})
	if err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}
	stored, err := a.store.GetProfile(p.ID)
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if stored.APIKey != "legacy-key-value" {
		t.Fatalf("test setup: key = %q", stored.APIKey)
	}

	a.syncProfileSecrets()

	stored, err = a.store.GetProfile(p.ID)
	if err != nil {
		t.Fatalf("GetProfile after sync: %v", err)
	}
	if stored.APIKey != "" {
		t.Fatalf("database still holds a key: %q", stored.APIKey)
	}
	ref := profileSecretRef(p.ID)
	got, err := a.secrets.Get(ref)
	if err != nil {
		t.Fatalf("credential store: %v", err)
	}
	if string(got) != "legacy-key-value" {
		t.Fatalf("credential = %q", got)
	}
	if key := a.secretForProfile(p.ID); key != "legacy-key-value" {
		t.Fatalf("secretForProfile = %q", key)
	}
	// The engine resolves the key for every request without the row carrying it.
	hydrated, err := a.engine.GetProfile(p.ID)
	if err != nil {
		t.Fatalf("engine.GetProfile: %v", err)
	}
	if hydrated.APIKey != "legacy-key-value" {
		t.Fatalf("engine key = %q", hydrated.APIKey)
	}

	// Idempotent: a second pass changes nothing and does not lose the key.
	a.syncProfileSecrets()
	if key := a.secretForProfile(p.ID); key != "legacy-key-value" {
		t.Fatalf("after second sync = %q", key)
	}
}

func TestStoreProfileKeyKeepsDatabaseEmpty(t *testing.T) {
	a := newTestApp(t)
	p, err := a.store.CreateProfile(domain.Profile{Name: "New", Kind: domain.ProfileAnthropic, Model: "claude"})
	if err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}
	if err := a.storeProfileKey(p.ID, "fresh-key"); err != nil {
		t.Fatalf("storeProfileKey: %v", err)
	}
	stored, _ := a.store.GetProfile(p.ID)
	if stored.APIKey != "" {
		t.Fatalf("database key = %q", stored.APIKey)
	}
	got, err := a.secrets.Get(profileSecretRef(p.ID))
	if err != nil || string(got) != "fresh-key" {
		t.Fatalf("credential = %q, %v", got, err)
	}
	if a.secrets.Mode() != secret.ModeKeychain {
		t.Fatalf("test backend mode = %q", a.secrets.Mode())
	}
}
