package preferences_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"poietica/assets"
	"poietica/internal/base/db"
	"poietica/internal/base/setting"
	"poietica/internal/contract"
	"poietica/internal/features/preferences"
	"poietica/internal/ui/theme"
	"poietica/internal/workbench/slot"
)

type legacy map[string]string

func (l legacy) LegacySetting(key string) (string, bool) {
	v, ok := l[key]
	return v, ok
}

func setup(t *testing.T, old legacy) (*preferences.Module, *setting.Store) {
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
		Registry: reg, Store: store, Legacy: old,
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

func TestLegacyImport(t *testing.T) {
	m, store := setup(t, legacy{
		"appearance.theme":   "dark",
		"default_workspace":  "/work",
		"confirm.delete":     "false",
		"notify.on_complete": "true",
		"ui.show_archived":   "true",
	})
	ctx := context.Background()
	mode, _, follow, err := m.Appearance(ctx)
	if err != nil || mode != "dark" || !follow {
		t.Fatalf("appearance = %q, %v, %v", mode, follow, err)
	}
	if v, _ := setting.GetString(ctx, store, setting.Workspace{}, preferences.KeyWorkspace); v != "/work" {
		t.Fatalf("workspace = %q", v)
	}
	if v, _ := setting.GetBool(ctx, store, setting.Workspace{}, preferences.KeyConfirmDelete); v {
		t.Fatal("confirm_delete imported as true")
	}
	if v, _ := setting.GetBool(ctx, store, setting.Workspace{}, preferences.KeyShowArchived); !v {
		t.Fatal("show_archived not imported")
	}
}

func TestNewValueWinsOverLegacy(t *testing.T) {
	m, store := setup(t, legacy{"appearance.theme": "dark"})
	ctx := context.Background()
	if err := store.SetUser(ctx, preferences.KeyTheme, "light"); err != nil {
		t.Fatal(err)
	}
	if err := m.SyncLegacy(ctx); err != nil {
		t.Fatal(err)
	}
	mode, _, _, _ := m.Appearance(ctx)
	if mode != "light" {
		t.Fatalf("mode = %q", mode)
	}
}

func TestPagesRender(t *testing.T) {
	m, _ := setup(t, nil)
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
	m, _ := setup(t, nil)
	reg := slot.New()
	if err := reg.Declare(contract.SlotSettingsPage, slot.Spec{}); err != nil {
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
	_, store := setup(t, nil)
	if err := store.SetUser(context.Background(), preferences.KeyTheme, "sepia"); err == nil {
		t.Fatal("invalid theme accepted")
	}
	if err := store.SetUser(context.Background(), preferences.KeyContrast, "on"); err != nil {
		t.Fatalf("valid contrast rejected: %v", err)
	}
}
