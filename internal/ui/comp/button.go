package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

type Variant uint8

const (
	Secondary Variant = iota
	Primary
	Ghost
	Danger
)

type Size uint8

const (
	SizeSM Size = iota
	SizeMD
	SizeLG
)

type ButtonProps struct {
	Label    string
	Icon     icon.Name
	Trailing icon.Name
	Variant  Variant
	Size     Size
	Disabled bool
	Loading  bool
	A11yName string
	Grow     bool
}

func Button(p ButtonProps) ui.Element {
	t := theme.T()
	labelStyle, height, pad, iconSize := buttonMetrics(t, p.Size)

	e := ui.ButtonBase().Style(buttonAttrs(t, p.Variant)...)
	e = e.Style(
		s.Height(height), s.Padding(0, pad), s.Gap(t.Space.Px6),
		s.Align(s.Center), s.Justify(s.Center), s.Radius(t.Radius.Control),
	)
	if p.Grow {
		e = e.Style(s.Grow(1))
	}
	if p.Disabled || p.Loading {
		e = e.Disabled(true)
	}
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	} else if p.Label == "" && p.Icon != "" {
		e = e.Label(string(p.Icon))
	}
	noteMissingA11y(string(p.Icon), p.Label, p.A11yName)
	fg := buttonFg(t, p.Variant)
	e.Children(func() {
		if p.Loading {
			Spinner(SpinnerProps{Size: iconSize})
		} else if p.Icon != "" {
			Icon(IconProps{Name: p.Icon, Size: iconSize, Color: fg})
		}
		if p.Label != "" {
			styleText(ui.Text(p.Label), labelStyle).Style(s.TextColor(fg))
		}
		if p.Trailing != "" {
			Icon(IconProps{Name: p.Trailing, Size: iconSize, Color: fg})
		}
	})
	return e
}

const buttonIconSize float32 = 15

func buttonMetrics(t *token.Set, s Size) (token.TextStyle, float32, float32, float32) {
	switch s {
	case SizeSM:
		return t.Text.Label, heightForSize(t, t.Size.ControlSM, t.Text.Label), t.Space.Px8, buttonIconSize
	case SizeLG:
		return t.Text.Body, heightForSize(t, t.Size.ControlLG, t.Text.Body), t.Space.Px16, buttonIconSize
	}
	return t.Text.Body, heightForSize(t, t.Size.ControlMD, t.Text.Body), t.Space.Px12, buttonIconSize
}

type IconButtonProps struct {
	Icon     icon.Name
	Size     Size
	Variant  Variant
	Disabled bool
	A11yName string
}

func IconButton(p IconButtonProps) ui.Element {
	t := theme.T()
	_, height, _, _ := buttonMetrics(t, p.Size)
	if p.Size == SizeSM {
		height = t.Size.HitTarget
	}
	e := ui.ButtonBase().Style(buttonAttrs(t, p.Variant)...)
	e = e.Style(
		s.Width(height), s.Height(height), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(t.Radius.Control),
	).Label(p.A11yName)
	if p.Disabled {
		e = e.Disabled(true)
	}
	noteMissingA11y(string(p.Icon), "", p.A11yName)
	e.Children(func() {
		Icon(IconProps{Name: p.Icon, Size: t.Size.IconMD, Color: buttonFg(t, p.Variant)})
	})
	return e
}
