package view_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"veylo/internal/features/workspace/view"
)

// TestMain pins the shipping language so the copy assertions stay meaningful.
func TestMain(m *testing.M) {
	_ = os.Setenv("MYGO_LOCALE", "zh-Hans")
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

func baseModel() *view.Model {
	text := "package a\n"
	diff := "@@ -1 +1 @@\n-one\n+two"
	term := "$ echo hi\nhi"
	command := ""
	m := &view.Model{
		Root: "/tmp/ws", Name: "ws", Branch: "main", IsGit: true, Trusted: false,
		Entries: map[string][]view.Entry{
			".": {
				{Name: "src", Path: "src", Dir: true},
				{Name: "a.txt", Path: "a.txt"},
			},
			"src": {{Name: "a.go", Path: "src/a.go"}},
		},
		Expanded:     map[string]bool{"src": true},
		PreviewText:  &text,
		Preview:      view.Preview{Path: "a.txt", Size: 10, Lines: 2},
		ReviewFiles:  []view.GitFile{{Code: " M", Path: "a.txt"}},
		Diff:         diff,
		TerminalText: &term,
		Command:      &command,
	}
	return m
}

func TestFilesTab(t *testing.T) {
	m := baseModel()
	tt := ui.NewTester(m.Page, 1100, 700)
	for _, want := range []string{"ws", "工作区尚未受信任", "文件", "src", "a.go", "a.txt"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	selected := ""
	m.OnSelectFile = func(path string) { selected = path }
	tt = ui.NewTester(m.Page, 1100, 700)
	if err := tt.Click("a.txt"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if selected != "a.txt" {
		t.Fatalf("selected = %q", selected)
	}
}

func TestReviewTab(t *testing.T) {
	m := baseModel()
	m.Tab = view.TabReview
	tt := ui.NewTester(m.Page, 1100, 700)
	for _, want := range []string{"审查", "未提交的改动", "a.txt", "+two"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestTerminalTabAndTrust(t *testing.T) {
	m := baseModel()
	m.Tab = view.TabTerminal
	tt := ui.NewTester(m.Page, 1100, 700)
	if !tt.HasText("终端") || !tt.HasText("信任并允许运行") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	trusted := false
	m.OnTrust = func(v bool) { trusted = v }
	tt = ui.NewTester(m.Page, 1100, 700)
	if err := tt.Click("信任并允许运行"); err != nil {
		t.Fatalf("Click trust: %v", err)
	}
	tt.Frame()
	if !trusted {
		t.Fatal("trust action not called")
	}
}

func TestTabsSwitch(t *testing.T) {
	m := baseModel()
	got := -1
	m.OnTab = func(tab int) { got = tab }
	tt := ui.NewTester(m.Page, 1100, 700)
	if err := tt.Click("审查"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if got != view.TabReview {
		t.Fatalf("tab = %d", got)
	}
}

func TestEmptyWorkspace(t *testing.T) {
	m := &view.Model{Entries: map[string][]view.Entry{}}
	tt := ui.NewTester(m.Page, 900, 600)
	if !tt.HasText("还没有选择工作区") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}
