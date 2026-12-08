package settingsui_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	

	"veylo/internal/ui/uitest"

	"veylo/internal/base/db"
	"veylo/internal/base/setting"
	"veylo/internal/locales"
	"veylo/internal/workbench/settingsui"
)

func testBuilder(t *testing.T) (*settingsui.Builder, *setting.Store) {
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
	for _, def := range []setting.Definition{
		{Key: "ui.theme", Kind: setting.KindString, Default: "veylo", Title: "Theme", Page: "appearance", Group: "Colors",
			Options:      []string{"veylo", "nord"},
			OptionLabels: map[string]string{"veylo": "Veylo", "nord": "Nord"}},
		{Key: "ui.zoom", Kind: setting.KindInt, Default: 100, Title: "Zoom", Page: "appearance", Group: "Layout"},
		{Key: "ui.reduceMotion", Kind: setting.KindBool, Default: false, Title: "Reduce motion", Page: "appearance", Group: "Layout"},
		{Key: "app.language", Kind: setting.KindString, Default: "zh-Hans", Title: "Language", Page: "general"},
	} {
		if err := reg.Register(def); err != nil {
			t.Fatalf("Register %s: %v", def.Key, err)
		}
	}
	reg.Freeze()
	return &settingsui.Builder{Registry: reg, Store: setting.NewStore(reg, h.DB), State: settingsui.NewState()}, setting.NewStore(reg, h.DB)
}

func TestPageGroupsAndRenders(t *testing.T) {
	b, _ := testBuilder(t)
	tt := uitest.New(t, func() {
		_ = b.Page("appearance", "Appearance", "How Veylo looks")
	}, 800, 600)
	for _, want := range []string{"Appearance", "How Veylo looks", "Theme", "Zoom", "Reduce motion", "Colors", "Layout"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestOptionLabelsRenderWithoutChangingTheValue(t *testing.T) {
	b, store := testBuilder(t)
	tt := uitest.New(t, func() {
		_ = b.Page("appearance", "Appearance", "")
	}, 800, 600)
	if !tt.HasText("Veylo") {
		t.Fatalf("the selected option's label is missing in %q", tt.Texts())
	}
	if tt.HasText("veylo") {
		t.Fatalf("the raw value is shown instead of its label in %q", tt.Texts())
	}
	value, err := setting.GetString(context.Background(), store, setting.Workspace{}, "ui.theme")
	if err != nil || value != "veylo" {
		t.Fatalf("value = %q err %v", value, err)
	}
}

func TestDefinitionsForPage(t *testing.T) {
	b, _ := testBuilder(t)
	defs := b.Registry.DefinitionsForPage("appearance")
	if len(defs) != 3 {
		t.Fatalf("definitions = %d", len(defs))
	}
	if defs[0].Group != "Colors" || defs[1].Group != "Layout" {
		t.Fatalf("group order = %q, %q", defs[0].Group, defs[1].Group)
	}
	if got := b.Registry.DefinitionsForPage("general"); len(got) != 1 || got[0].Key != "app.language" {
		t.Fatalf("general = %+v", got)
	}
}

// TestControlsCommitAsTheUserEdits checks the retained controls: the switch
// and the text field write their signals as the user changes them, and the
// row commits in the control's OnChange.
func TestControlsCommitAsTheUserEdits(t *testing.T) {
	b, store := testBuilder(t)
	tt := uitest.New(t, func() {
		_ = b.Page("appearance", "Appearance", "")
	}, 800, 600)

	if err := tt.Click("Reduce motion"); err != nil {
		t.Fatalf("Click switch: %v", err)
	}
	on, err := setting.GetBool(context.Background(), store, setting.Workspace{}, "ui.reduceMotion")
	if err != nil || !on {
		t.Fatalf("reduceMotion = %v err %v", on, err)
	}

	if err := tt.Click("Zoom"); err != nil {
		t.Fatalf("Click zoom field: %v", err)
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("150")
	zoom, err := setting.GetInt(context.Background(), store, setting.Workspace{}, "ui.zoom")
	if err != nil || zoom != 150 {
		t.Fatalf("zoom = %d err %v", zoom, err)
	}
}

// TestInvalidInputShowsTheError checks the retained error branch: a rejected
// value replaces the control with its message, and the message follows the
// error signal.
func TestInvalidInputShowsTheError(t *testing.T) {
	b, _ := testBuilder(t)
	tt := uitest.New(t, func() {
		_ = b.Page("appearance", "Appearance", "")
	}, 800, 600)
	if err := tt.Click("Zoom"); err != nil {
		t.Fatalf("Click zoom field: %v", err)
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("abc")
	if want := locales.WbEnterWholeNumber(); !tt.HasText(want) {
		t.Fatalf("error %q missing in %q", want, tt.Texts())
	}
}
