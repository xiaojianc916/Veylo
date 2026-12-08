package view_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/i18n"
	
	"veylo/internal/ui/uitest"

	"veylo/internal/features/models/view"
)

func TestMain(m *testing.M) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

func TestPickerListsAndSelects(t *testing.T) {
	selected := ""
	p := view.NewPicker()
	p.Options.Set([]view.Option{
		{ID: "a", Name: "GPT", Detail: "gpt-x", Tools: true},
		{ID: "b", Name: "Claude", Detail: "claude-x", Tools: true},
	})
	p.ActiveID.Set("a")
	p.OnSelect = func(id string) { selected = id }
	tt := uitest.New(t, func() { p.View() }, 400, 300)
	if !tt.HasText("GPT") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click("GPT"); err != nil {
		t.Fatalf("Click trigger: %v", err)
	}
	tt.Frame()
	if !tt.HasText("claude-x") {
		t.Fatalf("menu texts = %q", tt.Texts())
	}
	if err := tt.Click("Claude"); err != nil {
		t.Fatalf("Click option: %v", err)
	}
	tt.Frame()
	if selected != "b" {
		t.Fatalf("selected = %q", selected)
	}
}

func TestPickerEmpty(t *testing.T) {
	p := view.NewPicker()
	tt := uitest.New(t, func() { p.View() }, 400, 300)
	if !tt.HasText("选择模型") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestPickerFollowsActive sets the active profile after mount and expects the
// trigger to show it.
func TestPickerFollowsActive(t *testing.T) {
	p := view.NewPicker()
	p.Options.Set([]view.Option{
		{ID: "a", Name: "GPT", Detail: "gpt-x"},
		{ID: "b", Name: "Claude", Detail: "claude-x"},
	})
	p.ActiveID.Set("a")
	tt := uitest.New(t, func() { p.View() }, 400, 300)
	if !tt.HasText("GPT") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	p.ActiveID.Set("b")
	tt.Frame()
	if !tt.HasText("Claude") || tt.HasText("GPT") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}
