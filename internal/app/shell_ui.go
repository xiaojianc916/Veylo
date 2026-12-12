package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	iconset "veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
)

func shellButton(label, iconName string, variant comp.Variant, onClick func()) ui.Element {
	t := theme.T()
	textColor := t.Color.Fg.Default
	b := ui.ButtonBase().Style(
		s.Height(t.Size.ControlMD), s.Radius(t.Radius.Control),
		s.Padding(0, t.Space.Px12), s.Gap(t.Space.Px6),
		s.Align(s.Center), s.AlignSelf(s.Start),
	).Label(label)
	switch variant {
	case comp.Primary:
		textColor = t.Color.Accent.OnSolid
		b = b.Style(
			s.Background(t.Color.Accent.Solid),
			s.Hover(s.Background(t.Color.Accent.SolidHover)),
			s.Pressed(s.Background(t.Color.Accent.SolidPressed)),
		)
	case comp.Secondary:
		b = b.Style(
			s.Background(t.Color.Bg.Sunken),
			s.Hover(s.Background(t.Color.State.Hover)),
			s.Pressed(s.Background(t.Color.State.Pressed)),
		)
	case comp.Danger:
		textColor = t.Color.Danger.Fg
		b = b.Style(
			s.Background(t.Color.Danger.Subtle),
			s.Hover(s.Background(t.Color.Danger.SubtleHover)),
			s.Pressed(s.Background(t.Color.Danger.SubtleHover)),
		)
	default:
		b = b.Style(
			s.Hover(s.Background(t.Color.State.Hover)),
			s.Pressed(s.Background(t.Color.State.Pressed)),
		)
	}
	b.Children(func() {
		if iconName != "" {
			ui.Icon(iconset.SVG(iconset.Name(iconName))).Style(s.FontSize(t.Size.IconMD), s.TextColor(textColor))
		}
		ui.Text(label).Style(s.FontSize(t.Text.Body.Size), s.TextColor(textColor))
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

func shellIconButton(key, iconName, label string, size float32, active bool, onClick func()) ui.Element {
	t := theme.T()
	b := ui.ButtonBase()
	if key != "" {
		b = b.Key(key)
	}
	b = b.Style(
		s.Width(size), s.Height(size), s.Radius(t.Radius.Control),
		s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(t.Color.State.SelectedInactive)),
		s.Pressed(s.Background(t.Color.State.SelectedInactive)),
	).Label(label)
	if active {
		b = b.Style(s.Background(t.Color.State.SelectedInactive))
	}
	color := t.Color.Fg.Muted
	if active {
		color = t.Color.Fg.Default
	}
	b.Children(func() {
		icon := ui.Icon(iconset.SVG(iconset.Name(iconName))).Style(s.FontSize(t.Size.IconMD), s.TextColor(color))
		if !active {
			icon = icon.Style(s.GroupHover(s.TextColor(t.Color.Fg.Default)))
		}
		_ = icon
	})
	if onClick != nil {
		b.OnClick(onClick)
	}
	return b
}

func shellNavRow(label, iconName string, active bool, onClick func()) ui.Element {
	return comp.NavRow(comp.NavRowProps{
		Label: label, Icon: iconset.Name(iconName), Active: active, OnClick: onClick,
	})
}

func (a *App) windowDockToggle() {
	t := theme.T()
	toggle := comp.IconButton(comp.IconButtonProps{
		Icon: iconset.PanelRight, Size: comp.SizeSM, Variant: comp.Ghost,
		A11yName: locales.ConvToggleDock(),
	})
	if open := a.chat.View.DockOpen; open != nil {
		toggle = toggle.Style(s.When(open, s.Background(t.Color.State.SelectedInactive)))
	}
	if a.chat.View.OnToggleDock != nil {
		toggle.OnClick(a.chat.View.OnToggleDock)
	}
}

func (a *App) windowDockToggleShown() bool {
	if a.chat.View.OnToggleDock == nil {
		return false
	}
	return a.chat.View.Thread != "" || (a.shellState != nil && a.shellState.DockOpen)
}
