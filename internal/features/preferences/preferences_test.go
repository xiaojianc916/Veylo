package preferences_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"veylo/assets"
	"veylo/internal/base/db"
	"veylo/internal/base/setting"
	"veylo/internal/contract"
	"veylo/internal/features/preferences"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/slot"
)

func setup(t *testing.T) (*preferences.Module, *setting.Store) {
	t.Helper()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(t.TempDir(), "p.db"), Migrations: setting.Migrations(),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	reg := setting.NewRegistry()
	store := setting.NewStore(reg, h.DB)
	themes, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("themes: %v", err)
	}
	m := preferences.New(preferences.Deps{
		Registry: reg, Store: store,
		Themes:  theme.NewResolver(themes),
		Version: "test-version", DataDir: t.TempDir(),
	})
	if err := m.Register(); err != nil {
		t.Fatalf("Register: %v", err)
	}
	reg.Freeze()
	if err := m.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return m, store
}

func TestPagesRender(t *testing.T) {
	m, _ := setup(t)
	for _, page := range []string{preferences.PageGeneral, preferences.PageAppearance, preferences.PageAdvanced, preferences.PageAbout} {
		p := page
		tt := ui.NewTester(func(c *ui.Context) { _ = m.Page(c, p) }, 900, 800)
		if !tt.HasText(pageTitle(p)) {
			t.Errorf("%s: missing title in %q", p, tt.Texts())
		}
	}
}

func pageTitle(id string) string {
	for _, p := range preferences.Pages() {
		if p.ID == id {
			return p.Title
		}
	}
	return ""
}

func TestContributeSettingsPages(t *testing.T) {
	m, _ := setup(t)
	reg := slot.New()
	if err := reg.Declare(contract.SlotSettingsPage, slot.Spec{Groups: []string{
		contract.GroupSettingsApp, contract.GroupSettingsExtensions, contract.GroupSettingsSystem,
	}}); err != nil {
		t.Fatal(err)
	}
	m.Contribute(reg)
	got := reg.Contributions(contract.SlotSettingsPage, slot.Context{})
	if len(got) != len(preferences.Pages()) {
		t.Fatalf("contributions = %d", len(got))
	}
	found := false
	for _, c := range got {
		if c.Key == preferences.PageAppearance {
			found = true
		}
	}
	if !found {
		t.Fatal("appearance page not contributed")
	}
}

func TestAppearanceValidation(t *testing.T) {
	_, store := setup(t)
	if err := store.SetUser(context.Background(), preferences.KeyTheme, "sepia"); err == nil {
		t.Fatal("invalid theme accepted")
	}
	if err := store.SetUser(context.Background(), preferences.KeyContrast, "on"); err != nil {
		t.Fatalf("valid contrast rejected: %v", err)
	}
}
