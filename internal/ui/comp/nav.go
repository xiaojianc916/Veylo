package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

const NavRowHeight float32 = 32

type NavRowProps struct {
	Label   string
	Icon    icon.Name
	Active  bool
	OnClick func()
}

func NavRow(p NavRowProps) ui.Element {
	t := theme.T()
	e := ui.ButtonBase().Style(
		s.Height(NavRowHeight), s.Width(s.Fill), s.Radius(t.Radius.Control),
		s.Padding(0, t.Space.Px8), s.Gap(t.Space.Px8), s.Align(s.Center),
		s.Hover(s.Background(t.Color.State.Hover)),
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
