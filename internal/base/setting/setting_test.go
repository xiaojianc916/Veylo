package setting_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"poietica/internal/base/db"
	"poietica/internal/base/setting"
	"poietica/internal/kit/errs"
)

var approvalRank = map[string]int{"plan": 0, "ask": 1, "autoedit": 2, "auto": 3}

func newStore(t *testing.T) (*setting.Store, *db.Handle) {
	t.Helper()
	dir := t.TempDir()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path:       filepath.Join(dir, "s.db"),
		Migrations: setting.Migrations(),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { h.Close() })

	reg := setting.NewRegistry()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(reg.Register(setting.Definition{
		Key: "ui.theme", Kind: setting.KindString, Default: "acme.light",
		WorkspaceOverridable: true,
	}))
	must(reg.Register(setting.Definition{
		Key: "ui.zoom", Kind: setting.KindInt, Default: 100,
	}))
	must(reg.Register(setting.Definition{
		Key: "policy.approval", Kind: setting.KindString, Default: "ask",
		Options:    []string{"plan", "ask", "autoedit", "auto"},
		Restricted: true,
		Tighten: func(current, proposed any) (any, bool, error) {
			cur, _ := current.(string)
			prop, _ := proposed.(string)
			return prop, approvalRank[prop] > approvalRank[cur], nil
		},
	}))
	reg.Freeze()
	return setting.NewStore(reg, h.DB), h
}

func writeWorkspace(t *testing.T, root, body string) {
	t.Helper()
	dir := filepath.Join(root, ".poietica")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultsAndUserValues(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	ws := setting.Workspace{}
	if v, err := setting.GetString(ctx, s, ws, "ui.theme"); err != nil || v != "acme.light" {
		t.Fatalf("default = %q, %v", v, err)
	}
	if err := s.SetUser(ctx, "ui.theme", "acme.dark"); err != nil {
		t.Fatalf("SetUser: %v", err)
	}
	if v, _ := setting.GetString(ctx, s, ws, "ui.theme"); v != "acme.dark" {
		t.Fatalf("user value = %q", v)
	}
	if err := s.ResetUser(ctx, "ui.theme"); err != nil {
		t.Fatalf("ResetUser: %v", err)
	}
	if v, _ := setting.GetString(ctx, s, ws, "ui.theme"); v != "acme.light" {
		t.Fatalf("after reset = %q", v)
	}
}

func TestRejectsWrongType(t *testing.T) {
	s, _ := newStore(t)
	if err := s.SetUser(context.Background(), "ui.zoom", "big"); !errs.Is(err, errs.ErrInvalid) {
		t.Fatalf("wrong type error = %v", err)
	}
}

func TestWorkspaceOverrideNeedsTrust(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	root := t.TempDir()
	writeWorkspace(t, root, `{"ui.theme":"acme.solarized"}`)

	untrusted := setting.Workspace{Root: root}
	if v, _ := setting.GetString(ctx, s, untrusted, "ui.theme"); v != "acme.light" {
		t.Fatalf("untrusted workspace changed value to %q", v)
	}
	trusted := setting.Workspace{Root: root, Trusted: true}
	if v, _ := setting.GetString(ctx, s, trusted, "ui.theme"); v != "acme.solarized" {
		t.Fatalf("trusted workspace value = %q", v)
	}
}

func TestNonOverridableKeyIgnored(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	root := t.TempDir()
	writeWorkspace(t, root, `{"ui.zoom":150}`)
	ws := setting.Workspace{Root: root, Trusted: true}
	_, warnings, err := s.Resolve(ctx, ws)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if v, _ := setting.GetInt(ctx, s, ws, "ui.zoom"); v != 100 {
		t.Fatalf("zoom = %d, want the default 100", v)
	}
	if len(warnings.Ignored) == 0 {
		t.Fatal("no warning for a non-overridable key")
	}
}

func TestRestrictedTightenWorksUntrusted(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	root := t.TempDir()
	writeWorkspace(t, root, `{"policy.approval":"plan"}`)
	ws := setting.Workspace{Root: root} // untrusted: tightening is still allowed
	if v, _ := setting.GetString(ctx, s, ws, "policy.approval"); v != "plan" {
		t.Fatalf("approval = %q, want the tighter plan", v)
	}
}

func TestRestrictedWidenNeedsConfirmation(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	root := t.TempDir()
	writeWorkspace(t, root, `{"policy.approval":"auto"}`)
	ws := setting.Workspace{Root: root, Trusted: true}
	if v, _ := setting.GetString(ctx, s, ws, "policy.approval"); v != "ask" {
		t.Fatalf("approval = %q before confirmation, want ask", v)
	}
	if err := s.ConfirmWorkspace(ctx, ws); err != nil {
		t.Fatalf("ConfirmWorkspace: %v", err)
	}
	if v, _ := setting.GetString(ctx, s, ws, "policy.approval"); v != "auto" {
		t.Fatalf("approval = %q after confirmation, want auto", v)
	}
	// Editing the file invalidates the confirmation.
	writeWorkspace(t, root, `{"policy.approval":"autoedit"}`)
	if v, _ := setting.GetString(ctx, s, ws, "policy.approval"); v != "ask" {
		t.Fatalf("approval = %q after file edit, want ask", v)
	}
}
