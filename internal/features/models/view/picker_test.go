package view_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"poietica/internal/features/models/view"
)

func TestPickerListsAndSelects(t *testing.T) {
	selected := ""
	open := false
	p := &view.Picker{
		Open: &open,
		Options: []view.Option{
			{ID: "a", Name: "GPT", Detail: "gpt-x", Tools: true},
			{ID: "b", Name: "Claude", Detail: "claude-x", Tools: true},
		},
		ActiveID: "a",
		OnSelect: func(id string) { selected = id },
	}
	tt := ui.NewTester(func(c *ui.Context) { _ = p.View(c) }, 400, 300)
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
	open := false
	p := &view.Picker{Open: &open}
	tt := ui.NewTester(func(c *ui.Context) { _ = p.View(c) }, 400, 300)
	if !tt.HasText("选择模型") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}
