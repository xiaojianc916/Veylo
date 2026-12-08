package pattern_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"veylo/assets"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

func TestToolbarOverflowHidesAndReveals(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatal(err)
	}
	res := theme.NewResolver(reg).Resolve(theme.Inputs{Mode: theme.ModeLight})
	theme.Enter(res)
	clicked := ""
	tt := ui.NewTester(func(c *ui.Context) {
		pattern.Toolbar(c, pattern.ToolbarProps{
			Max: 1, MoreLabel: "More actions",
			Items: []pattern.ToolbarItem{
				{Icon: icon.Copy, Label: "Copy", A11yName: "Copy", OnClick: func() { clicked = "copy" }},
				{Icon: icon.Trash, Label: "Delete", A11yName: "Delete", OnClick: func() { clicked = "delete" }},
			},
		})
	}, 240, 160)
	if !tt.HasText("Copy") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if tt.HasText("Delete") {
		t.Fatalf("overflow item shown before opening: %q", tt.Texts())
	}
	if err := tt.Click("More actions"); err != nil {
		t.Fatalf("Click overflow: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Delete") {
		t.Fatalf("overflow menu did not open: %q", tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("Click item: %v", err)
	}
	tt.Frame()
	if clicked != "delete" {
		t.Fatalf("clicked = %q", clicked)
	}
}
