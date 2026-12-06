package dock_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"poietica/assets"
	"poietica/internal/ui/theme"
	"poietica/internal/workbench/dock"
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
		{Kind: dock.KindSideChat, Title: "辅助对话", Offer: true, Build: func(c *ui.Context) { ui.Text(c, "side body") }},
		{Kind: dock.KindFiles, Title: "文件", Offer: true, Build: func(c *ui.Context) { ui.Text(c, "files body") }},
	}
}

func TestLauncherShowsEveryOfferedPanel(t *testing.T) {
	inTheme(t)
	state := &dock.State{}
	m := &dock.Model{State: state, Panels: panels()}
	tt := ui.NewTester(m.View, 560, 720)
	for _, want := range []string{"辅助对话", "文件"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestLauncherOpensAPanel(t *testing.T) {
	inTheme(t)
	opened := dock.Kind("")
	state := &dock.State{OnOpen: func(kind dock.Kind) { opened = kind }}
	m := &dock.Model{State: state, Panels: panels()}
	tt := ui.NewTester(m.View, 560, 720)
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
	state := &dock.State{
		Active: dock.KindSideChat, Tabs: []dock.Kind{dock.KindSideChat, dock.KindFiles},
		OnSelect: func(kind dock.Kind) { selected = kind },
	}
	m := &dock.Model{State: state, Panels: panels()}
	tt := ui.NewTester(m.View, 560, 720)
	if !tt.HasText("side body") {
		t.Fatalf("active body missing: %q", tt.Texts())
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
	state := &dock.State{}
	m := &dock.Model{State: state}
	tt := ui.NewTester(m.View, 560, 720)
	if !tt.HasText("没有面板") && !tt.HasText("还没有打开的面板") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}
