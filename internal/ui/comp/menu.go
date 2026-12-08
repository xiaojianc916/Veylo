package comp

import (
	s "github.com/egoist/mygo/style"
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
func MenuPanel(panel ui.Element, width float32) ui.Element {
	t := theme.T()
	panel = panel.Style(
		s.Padding(t.Space.Px4), s.Radius(t.Radius.Control),
		s.Background(t.Color.Bg.Raised),
		s.BorderWidth(t.Border.Default), s.BorderColor(t.Color.Border.Default),
	)
	if width > 0 {
		panel = panel.Style(s.Width(width))
	}
	return elevation(panel, t.Elevation.Overlay)
}

func MenuRowList() ui.Element {
	return ui.Column().Style(s.Gap(MenuRowGap))
}

type MenuRowProps struct {
	// Chosen marks the row as the current value. It takes no fill; the caller
	// draws the trailing check inside Build.
	Chosen   bool
	Disabled bool
	OnClick  func()
	Build    func()
}

// MenuRow paints one option of a dropdown. OnClick runs as it is chosen.
func MenuRow(row ui.Element, p MenuRowProps) ui.Element {
	t := theme.T()
	row = row.Style(
		s.Height(MenuRowHeight), s.Width(s.Fill), s.Radius(t.Space.Px6),
		s.Padding(0, t.Space.Px8), s.Gap(t.Space.Px8), s.Align(s.Center),
		s.TextColor(t.Color.Fg.Default),
		s.Hover(s.Background(t.Color.State.Hover)),
		s.FocusVisible(s.Background(t.Color.State.SelectedInactive)),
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
