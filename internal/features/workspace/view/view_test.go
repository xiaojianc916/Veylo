package view_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/i18n"
	
	"veylo/internal/ui/uitest"

	"veylo/internal/features/workspace/view"
)

// TestMain pins the shipping language so the copy assertions stay meaningful.
func TestMain(m *testing.M) {
	_ = os.Setenv("MYGO_LOCALE", "zh-Hans")
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

func baseModel() *view.Model {
	m := view.NewModel()
	m.Root.Set("/tmp/ws")
	m.Name.Set("ws")
	m.Branch.Set("main")
	m.IsGit.Set(true)
	m.Entries.Set(map[string][]view.Entry{
		".": {
			{Name: "src", Path: "src", Dir: true},
			{Name: "a.txt", Path: "a.txt"},
		},
		"src": {{Name: "a.go", Path: "src/a.go"}},
	})
	m.Expanded.Set(map[string]bool{"src": true})
	m.PreviewText.Set("package a\n")
	m.Preview.Set(view.Preview{Path: "a.txt", Size: 10, Lines: 2})
	m.ReviewFiles.Set([]view.GitFile{{Code: " M", Path: "a.txt"}})
	m.Diff.Set("@@ -1 +1 @@\n-one\n+two")
	m.TerminalText.Set("$ echo hi\nhi")
	return m
}

func TestFilesTab(t *testing.T) {
	m := baseModel()
	tt := uitest.New(t, m.Page, 1100, 700)
	for _, want := range []string{"ws", "工作区尚未受信任", "文件", "src", "a.go", "a.txt"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	selected := ""
	m.OnSelectFile = func(path string) { selected = path }
	tt = uitest.New(t, m.Page, 1100, 700)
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
	m.Tab.Set(view.TabReview)
	tt := uitest.New(t, m.Page, 1100, 700)
	for _, want := range []string{"审查", "未提交的改动", "a.txt", "+two"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestTerminalTabAndTrust(t *testing.T) {
	m := baseModel()
	m.Tab.Set(view.TabTerminal)
	tt := uitest.New(t, m.Page, 1100, 700)
	if !tt.HasText("终端") || !tt.HasText("信任并允许运行") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	trusted := false
	m.OnTrust = func(v bool) { trusted = v }
	tt = uitest.New(t, m.Page, 1100, 700)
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
	tt := uitest.New(t, m.Page, 1100, 700)
	if err := tt.Click("审查"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if got != view.TabReview {
		t.Fatalf("tab = %d", got)
	}
}

func TestEmptyWorkspace(t *testing.T) {
	m := view.NewModel()
	tt := uitest.New(t, m.Page, 900, 600)
	if !tt.HasText("还没有选择工作区") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestFilesFollowSignals loads the tree and the preview after mount.
func TestFilesFollowSignals(t *testing.T) {
	m := view.NewModel()
	tt := uitest.New(t, m.Page, 1100, 700)
	if !tt.HasText("还没有选择工作区") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.Root.Set("/tmp/ws")
	m.Name.Set("ws")
	m.Entries.Set(map[string][]view.Entry{".": {{Name: "a.txt", Path: "a.txt"}}})
	tt.Frame()
	if !tt.HasText("a.txt") || tt.HasText("还没有选择工作区") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.Expanded.Set(map[string]bool{})
	m.Preview.Set(view.Preview{Path: "a.txt", Lines: 1})
	m.PreviewText.Set("hello\n")
	tt.Frame()
	if !tt.HasText("a.txt") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestTerminalFollowsOutput types output after mount and expects the terminal
// pane to replace its empty state.
func TestTerminalFollowsOutput(t *testing.T) {
	m := baseModel()
	m.Tab.Set(view.TabTerminal)
	tt := uitest.New(t, m.Page, 1100, 700)
	m.TerminalText.Set("")
	tt.Frame()
	if !tt.HasText("命令输出") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	m.TerminalText.Set("$ echo hi\nhi")
	tt.Frame()
	if tt.HasText("命令输出") {
		t.Fatalf("empty state still shows: %q", tt.Texts())
	}
	if !tt.HasText("hi") {
		t.Fatalf("output missing: %q", tt.Texts())
	}
}
