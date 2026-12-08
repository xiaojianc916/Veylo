package comp

import (
	"log"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"

	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

type TextProps struct {
	Text string
	// Style selects a typographic role. Zero means Body.
	Style token.TextStyle
	// Color overrides the role's default foreground. Zero means the theme's
	// default text color.
	Color s.Color
	// MaxLines truncates with an ellipsis. Zero means unlimited.
	MaxLines   int
	Selectable bool
}

func Text(p TextProps) ui.Element {
	t := theme.T()
	style := p.Style
	if style.Size == 0 {
		style = t.Text.Body
	}
	color := p.Color
	if !color.IsSet() {
		color = t.Color.Fg.Default
	}
	e := styleText(ui.Text(p.Text), style).Style(s.TextColor(color), s.MaxLines(p.MaxLines))
	if p.Selectable {
		e = e.Selectable()
	}
	return e
}

// styleText applies family, size, weight and line height. mygo has no family
// switch per element; the window font comes from the native theme, and code
// text overrides it where the Markdown and code views need it.
func styleText(e ui.Element, st token.TextStyle) ui.Element {
	return e.Style(s.FontSize(st.Size), s.FontWeight(st.Weight), s.LineHeight(st.LineHeight))
}

type IconProps struct {
	Name  icon.Name
	Size  float32
	Color s.Color
}

func Icon(p IconProps) ui.Element {
	t := theme.T()
	size := p.Size
	if size <= 0 {
		size = t.Size.IconMD
	}
	color := p.Color
	if !color.IsSet() {
		color = t.Color.Fg.Muted
	}
	if icon.SVG(p.Name) == nil {
		return ui.Element{}
	}
	return ui.Icon(icon.SVG(p.Name)).Style(s.Width(size), s.Height(size), s.TextColor(color))
}

type DividerProps struct {
	// Vertical draws a hairline between side-by-side items.
	Vertical bool
	// Inset is how far the line starts from its container's start edge.
	Inset float32
}

func Divider(p DividerProps) ui.Element {
	t := theme.T()
	e := ui.Divider()
	if p.Vertical {
		return e.Style(s.Width(t.Border.Hairline), s.MarginX(p.Inset), s.AlignSelf(s.Stretch), s.Background(t.Color.Border.Subtle))
	}
	return e.Style(s.Height(t.Border.Hairline), s.MarginY(p.Inset), s.Background(t.Color.Border.Subtle))
}

type BadgeProps struct {
	Label string
	Tone  Role
	// Dot draws a leading status dot instead of a filled badge.
	Dot bool
}

// Role selects a status hue for tones.
type Role uint8

const (
	RoleNeutral Role = iota
	RoleAccent
	RoleSuccess
	RoleWarning
	RoleDanger
	RoleInfo
)

func roleColors(t *token.Set, r Role) token.Role {
	switch r {
	case RoleAccent:
		return t.Color.Accent
	case RoleSuccess:
		return t.Color.Success
	case RoleWarning:
		return t.Color.Warning
	case RoleDanger:
		return t.Color.Danger
	case RoleInfo:
		return t.Color.Info
	}
	return token.Role{
		Solid:        t.Color.Bg.Sunken,
		SolidHover:   t.Color.Bg.Sunken,
		SolidPressed: t.Color.Bg.Sunken,
		OnSolid:      t.Color.Fg.Muted,
		Subtle:       t.Color.Bg.Sunken,
		SubtleHover:  t.Color.Bg.Sunken,
		Fg:           t.Color.Fg.Muted,
		Border:       t.Color.Border.Default,
	}
}

func Badge(p BadgeProps) ui.Element {
	t := theme.T()
	role := roleColors(t, p.Tone)
	if p.Dot {
		e := ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center))
		ui.Row().Style(s.Width(6), s.Height(6), s.Radius(t.Radius.Pill), s.Background(role.Solid))
		styleText(ui.Text(p.Label), t.Text.Caption).Style(s.TextColor(t.Color.Fg.Muted))
		return e
	}
	e := ui.Row().Style(s.Gap(t.Space.Px4), s.Align(s.Center), s.Padding(t.Space.Px2, t.Space.Px6), s.Radius(t.Radius.Pill), s.Background(role.Subtle))
	styleText(ui.Text(p.Label), t.Text.Caption).Style(s.TextColor(role.Fg))
	return e
}

type ChipProps struct {
	Label    string
	Icon     icon.Name
	Selected bool
	Disabled bool
	// OnRemove, when non-nil, shows a remove button.
	OnRemove func()
	OnClick  func()
}

func Chip(p ChipProps) ui.Element {
	t := theme.T()
	e := ui.ButtonBase().Style(
		s.Padding(t.Space.Px2, t.Space.Px8), s.Radius(t.Radius.Pill), s.Height(t.Size.ControlSM),
		s.Gap(t.Space.Px4), s.Align(s.Center),
		s.Background(t.Color.Bg.Sunken), s.TextColor(t.Color.Fg.Muted),
		s.When(p.Selected, s.Background(t.Color.Accent.Subtle), s.TextColor(t.Color.Accent.Fg)),
		s.Hover(s.Background(t.Color.State.Hover), s.TextColor(t.Color.Fg.Default)),
		s.Pressed(s.Background(t.Color.State.Pressed), s.TextColor(t.Color.Fg.Default)),
		s.FocusVisible(s.BorderWidth(t.Border.Default), s.BorderColor(t.Color.Border.Focus), s.TextColor(t.Color.Fg.Default)),
		s.Disabled(s.Background(t.Color.Bg.Sunken), s.TextColor(t.Color.Fg.Disabled)),
	)
	if p.Disabled {
		e = e.Disabled(true)
	}
	if p.OnClick != nil && !p.Disabled {
		e = e.OnClick(p.OnClick)
	}
	e.Children(func() {
		if p.Icon != "" {
			Icon(IconProps{Name: p.Icon, Size: t.Size.IconSM})
		}
		styleText(ui.Text(p.Label), t.Text.Caption)
		if p.OnRemove != nil {
			btn := IconButton(IconButtonProps{Icon: icon.Close, Size: SizeSM, A11yName: locales.DsRemove()})
			btn.OnClick(func() {
				p.OnRemove()
			})
		}
	})
	return e
}

type KbdProps struct{ Keys string }

func Kbd(p KbdProps) ui.Element {
	t := theme.T()
	e := ui.Row().Style(s.Padding(t.Space.Px2, t.Space.Px4), s.Radius(t.Space.Px4), s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default), s.Background(t.Color.Bg.Surface))
	styleText(ui.Text(p.Keys), t.Text.Caption).Style(s.TextColor(t.Color.Fg.Muted))
	return e
}

type AvatarProps struct {
	Name  string
	Image *ui.Bitmap
	Size  float32
}

func Avatar(p AvatarProps) ui.Element {
	t := theme.T()
	size := p.Size
	if size <= 0 {
		size = t.Size.ControlMD
	}
	return ui.Avatar(p.Name, p.Image).Style(s.Width(size), s.Height(size))
}

type SpinnerProps struct{ Size float32 }

// Spinner shows indeterminate progress. It keeps animating under Reduce
// Motion: mygo's Loop is exempt from that preference because it communicates
// that work is happening.
func Spinner(p SpinnerProps) ui.Element {
	t := theme.T()
	size := p.Size
	if size <= 0 {
		size = t.Size.IconMD
	}
	return ui.Spinner().Style(s.Width(size), s.Height(size), s.TextColor(t.Color.Accent.Solid))
}

// a11yWarned remembers the controls already reported, so a warning is not
// repeated for every rebuild of the same view. Views build on the UI thread,
// so the map needs no lock.
//
//archcheck:ui-thread-state
var a11yWarned = map[string]bool{}

// noteMissingA11y logs once per control when a control with no visible label
// has no accessible name. Plan 4.7 makes A11yName required for icon-only
// controls.
func noteMissingA11y(iconName, label, a11y string) {
	if a11y != "" || label != "" || iconName == "" {
		return
	}
	if a11yWarned[iconName] {
		return
	}
	a11yWarned[iconName] = true
	log.Printf("comp: icon-only control %q has no A11yName", iconName)
}
