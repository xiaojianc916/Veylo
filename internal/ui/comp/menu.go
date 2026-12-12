package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/theme"
)

const (
	MenuRowHeight float32 = 28
	MenuRowGap    float32 = 2
)

func MenuPanel(panel ui.Element, width float32) ui.Element {
	t := theme.T()
	panel = panel.Style(
		s.Padding(t.Space.Px4), s.Radius(t.Radius.Control),
		s.Background(t.Color.Menu.Surface),
		s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Menu.Border),
	)
	if width > 0 {
		panel = panel.Style(s.Width(width))
	}
	return elevation(panel, t.Elevation.Raised)
}

func MenuRowList() ui.Element {
	return ui.Column().Style(s.Gap(MenuRowGap))
}

type MenuRowProps struct {
	Chosen   bool
	Disabled bool
	OnClick  func()
	Build    func()
}

func MenuRow(row ui.Element, p MenuRowProps) ui.Element {
	t := theme.T()
	row = row.Style(
		s.Height(MenuRowHeight), s.Width(s.Fill), s.Radius(t.Space.Px6),
		s.Padding(0, t.Space.Px8), s.Gap(t.Space.Px8), s.Align(s.Center),
		s.TextColor(t.Color.Menu.Ink),
		s.Hover(s.Background(t.Color.Menu.Hover)),
		s.FocusVisible(s.Background(t.Color.Menu.Hover)),
	)
	if p.Disabled {
		row = row.Disabled(true)
	}
	if p.OnClick != nil && !p.Disabled {
		row = row.OnClick(p.OnClick)
	}
	if p.Build != nil {
		row.Children(p.Build)
	}
	return row
}
