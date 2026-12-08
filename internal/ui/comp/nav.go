package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

// NavRowHeight is one navigation row in the window sidebar and in the settings
// sidebar, in DIPs.
const NavRowHeight float32 = 32

// NavRowProps configures NavRow. Active marks the row the route names.
type NavRowProps struct {
	Label   string
	Icon    icon.Name
	Active  bool
	OnClick func()
}

// NavRow is one row of a sidebar's navigation list. It is the single row both
// sidebars draw: the window's 新建对话 / 插件 / 自动化 rows and the settings
// section rows, so their geometry, hover and selection never drift apart.
func NavRow(p NavRowProps) ui.Element {
	t := theme.T()
	e := ui.ButtonBase().Style(
		s.Height(NavRowHeight), s.Width(s.Fill), s.Radius(t.Radius.Control),
		s.Padding(0, t.Space.Px8), s.Gap(t.Space.Px8), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
		// A held press keeps the hover tone: the selection fill rendered
		// near-black for a held press, a visible flash on every nav click.
		s.Pressed(s.Background(t.Color.State.Hover)),
		s.When(p.Active, s.Background(t.Color.State.SelectedInactive)),
	).Label(p.Label)
	e.Children(func() {
		ui.Icon(icon.SVG(p.Icon)).Style(s.FontSize(t.Size.IconMD), s.TextColor(t.Color.Fg.Muted))
		ui.Text(p.Label).Style(s.FontSize(t.Text.Label.Size), s.TextColor(t.Color.Fg.Default), s.Grow(1))
	})
	if p.OnClick != nil {
		e.OnClick(p.OnClick)
	}
	return e
}
