package comp

import (
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/theme"
)

// The dropdown look, shared by every menu and select in the product.
//
// A panel is one inset surface with an 8 DIP corner; its options are 28 DIP
// rows 6 DIP rounded and 2 DIP apart. The row under the pointer takes the hover
// face, never the accent, and the chosen row keeps the panel face: a trailing
// check says which one is chosen. Filling the chosen row with the accent reads
// as a button, not as a list with one item marked.
const (
	MenuRowHeight float32 = 28
	MenuRowGap    float32 = 2
)

// MenuPanel styles the popup a menu or a select opens; callers fill it with
// MenuRowList.
func MenuPanel(c *ui.Context, panel ui.Element, width float32) ui.Element {
	t := theme.T(c)
	panel.Padding(t.Space.Px4).Radius(t.Radius.Control).
		Background(t.Color.Bg.Raised).Border(t.Border.Default, t.Color.Border.Default)
	if width > 0 {
		panel.Width(width)
	}
	return elevation(panel, t.Elevation.Overlay)
}

func MenuRowList(c *ui.Context) ui.Element {
	return ui.Column(c).Gap(MenuRowGap)
}

type MenuRowProps struct {
	// Chosen marks the row as the current value. It takes no fill; the caller
	// draws the trailing check inside Build.
	Chosen   bool
	Disabled bool
	Build    func()
}

// MenuRow paints one option of a dropdown and reports whether it was clicked
// this frame.
func MenuRow(c *ui.Context, row ui.Element, p MenuRowProps) bool {
	t := theme.T(c)
	if p.Disabled {
		row.Disabled(true)
	}
	row.Height(MenuRowHeight).FillWidth().Radius(t.Space.Px6).
		Padding(0, t.Space.Px8).Gap(t.Space.Px8).AlignItems(ui.Center)
	if !p.Disabled {
		switch {
		case row.Hovered():
			row.Background(t.Color.State.Hover)
		case row.FocusVisible():
			row.Background(t.Color.State.SelectedInactive)
		}
	}
	row.TextColor(t.Color.Fg.Default)
	row.Children(p.Build)
	return row.Clicked() && !p.Disabled
}
