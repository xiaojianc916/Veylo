package dock_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	
	"veylo/internal/ui/uitest"

	"veylo/assets"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/dock"
)

func TestMain(m *testing.M) {
	_ = os.Setenv("MYGO_LOCALE", "zh-Hans")
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

// inTheme enters a resolved theme for the duration of the test frame.
func inTheme(t *testing.T) {
	t.Helper()
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	theme.Enter(theme.NewResolver(reg).Resolve(theme.Inputs{Mode: theme.ModeLight}))
}

func panels() []dock.Panel {
	return []dock.Panel{
		{Kind: dock.KindSideChat, Title: "辅助对话", Offer: true, Build: func() { ui.Text("side body") }},
		{Kind: dock.KindFiles, Title: "文件", Offer: true, Build: func() { ui.Text("files body") }},
	}
}

func TestLauncherShowsEveryOfferedPanel(t *testing.T) {
	inTheme(t)
	m := dock.NewModel(panels())
	tt := uitest.New(t, m.View, 560, 720)
	for _, want := range []string{"辅助对话", "文件"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestLauncherOpensAPanel(t *testing.T) {
	inTheme(t)
	opened := dock.Kind("")
	m := dock.NewModel(panels())
	m.State.OnOpen = func(kind dock.Kind) { opened = kind }
	tt := uitest.New(t, m.View, 560, 720)
	if err := tt.Click("文件"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	if opened != dock.KindFiles {
		t.Fatalf("opened = %q", opened)
	}
}

func TestStripSwitchesTabs(t *testing.T) {
	inTheme(t)
	selected := dock.Kind("")
	m := dock.NewModel(panels())
	m.State.Active.Set(dock.KindSideChat)
	m.State.Tabs.Set([]dock.Kind{dock.KindSideChat, dock.KindFiles})
	m.State.OnSelect = func(kind dock.Kind) { selected = kind }
	tt := uitest.New(t, m.View, 560, 720)
	if !tt.HasText("side body") {
		t.Fatalf("active body missing: %q", tt.Texts())
	}
	if !tt.HasText("文件") {
		t.Fatalf("tab missing: %q", tt.Texts())
	}
	if err := tt.Click("文件"); err != nil {
		t.Fatalf("Click tab: %v", err)
	}
	if selected != dock.KindFiles {
		t.Fatalf("selected = %q", selected)
	}
}

func TestEmptyDockShowsTheEmptyState(t *testing.T) {
	inTheme(t)
	m := dock.NewModel(nil)
	tt := uitest.New(t, m.View, 560, 720)
	if !tt.HasText("没有面板") && !tt.HasText("还没有打开的面板") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestOpeningATabReplacesTheLauncher checks the retained view: a tab opened
// after the first frame remounts the strip and body without running View again.
func TestOpeningATabReplacesTheLauncher(t *testing.T) {
	inTheme(t)
	m := dock.NewModel(panels())
	tt := uitest.New(t, m.View, 560, 720)
	if tt.HasText("files body") {
		t.Fatalf("body shown before a tab opened: %q", tt.Texts())
	}
	m.State.Tabs.Set([]dock.Kind{dock.KindFiles})
	m.State.Active.Set(dock.KindFiles)
	tt.Frame()
	if !tt.HasText("files body") {
		t.Fatalf("body missing after opening the tab: %q", tt.Texts())
	}
	m.State.Active.Set(dock.KindSideChat)
	tt.Frame()
	if !tt.HasText("side body") {
		t.Fatalf("body did not follow the active tab: %q", tt.Texts())
	}
}
