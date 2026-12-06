package comp

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/ui/icon"
	"poietica/internal/ui/theme"
	"poietica/internal/ui/token"
)

// Variant is the visual weight of a button.
type Variant uint8

const (
	// Secondary is the default: a bordered surface button.
	Secondary Variant = iota
	Primary
	Ghost
	Danger
)

// Size is a control size.
type Size uint8

const (
	SizeSM Size = iota
	SizeMD
	SizeLG
)

// ButtonProps configures Button. The zero value is a secondary, medium button.
type ButtonProps struct {
	Label    string
	Icon     icon.Name
	Trailing icon.Name
	Variant  Variant
	Size     Size
	Disabled bool
	Loading  bool
	// A11yName names a button whose label is empty, which is required for icon
	// buttons and reported in development builds.
	A11yName string
	// Grow makes the button fill its row.
	Grow bool
}

// Button builds a button and reports whether it was clicked this frame.
func Button(c *ui.Context, p ButtonProps) ui.Element {
	t := theme.T(c)
	labelStyle, height, pad, iconSize := buttonMetrics(t, p.Size)

	e := ui.ButtonBase(c)
	if p.Disabled || p.Loading {
		e = e.Disabled(true)
	}
	st := StateOf(e)
	style := buttonStyle(t, p.Variant, st)
	e = style.apply(e)
	e = e.Height(height).Padding(0, pad).Gap(t.Space.Px6).
		AlignItems(ui.Center).Justify(ui.Center).Radius(t.Radius.Control)
	if p.Grow {
		e = e.Grow(1)
	}
	// Only name the button when the visible label is absent or different;
	// a duplicate accessibility label would double the text node and confuse
	// click targeting by label.
	if p.A11yName != "" {
		e = e.Label(p.A11yName)
	} else if p.Label == "" && p.Icon != "" {
		e = e.Label(string(p.Icon))
	}
	e.Children(func() {
		if p.Loading {
			Spinner(c, SpinnerProps{Size: iconSize})
		} else if p.Icon != "" {
			Icon(c, IconProps{Name: p.Icon, Size: iconSize})
		}
		if p.Label != "" {
			styleText(ui.Text(c, p.Label), labelStyle)
		}
		if p.Trailing != "" {
			Icon(c, IconProps{Name: p.Trailing, Size: iconSize})
		}
	})
	return e
}

// buttonIconSize is the glyph size in text buttons. The product has always
// drawn button glyphs one step below the 16 DIP icon standard; keeping the
// value here stops a button size change from resizing its icon.
const buttonIconSize float32 = 15

// buttonMetrics returns the text style, height, horizontal padding and icon
// size for a control size.
func buttonMetrics(t *token.Set, s Size) (token.TextStyle, float32, float32, float32) {
	switch s {
	case SizeSM:
		return t.Text.Label, heightForSize(t, t.Size.ControlSM, t.Text.Label), t.Space.Px8, buttonIconSize
	case SizeLG:
		return t.Text.Body, heightForSize(t, t.Size.ControlLG, t.Text.Body), t.Space.Px16, buttonIconSize
	}
	return t.Text.Body, heightForSize(t, t.Size.ControlMD, t.Text.Body), t.Space.Px12, buttonIconSize
}

// buttonStyle is the whole visual matrix of a button: every variant in every
// state. It is a pure function so the matrix can be table-tested.
func buttonStyle(t *token.Set, v Variant, s State) style {
	if s.Disabled {
		return style{
			bg:          t.Color.Bg.Sunken,
			fg:          t.Color.Fg.Disabled,
			border:      t.Color.Border.Subtle,
			borderWidth: t.Border.Default,
			radius:      t.Radius.Control,
		}
	}
	var base, hover, pressed, fg, border ui.Color
	switch v {
	case Primary:
		base, hover, pressed = t.Color.Accent.Solid, t.Color.Accent.SolidHover, t.Color.Accent.SolidPressed
		fg = t.Color.Accent.OnSolid
		border = base
	case Danger:
		base, hover, pressed = t.Color.Danger.Solid, t.Color.Danger.SolidHover, t.Color.Danger.SolidPressed
		fg = t.Color.Danger.OnSolid
		border = base
	case Ghost:
		base, hover, pressed = ui.Color{}, t.Color.State.Hover, t.Color.State.Pressed
		fg = t.Color.Fg.Default
		border = ui.Color{}
	default:
		base = t.Color.Bg.Surface
		hover = blend(t.Color.State.Hover, t.Color.Bg.Surface)
		pressed = blend(t.Color.State.Pressed, t.Color.Bg.Surface)
		fg = t.Color.Fg.Default
		border = t.Color.Border.Default
	}
	bg := base
	switch {
	case s.Pressed:
		bg = pressed
	case s.Hovered:
		bg = hover
	}
	out := style{bg: bg, fg: fg, border: border, radius: t.Radius.Control}
	if border.A != 0 {
		out.borderWidth = t.Border.Default
	}
	if s.Focused {
		out.border = t.Color.Border.Focus
		out.borderWidth = t.Border.Strong
	}
	return out
}

// IconButtonProps configures IconButton.
type IconButtonProps struct {
	Icon     icon.Name
	Size     Size
	Variant  Variant
	Disabled bool
	// A11yName is required: the button has no visible label.
	A11yName string
}

// IconButton is a square icon-only button. Its glyph stays at the 16 DIP
// standard at every hit-area size, as the shell's icon controls always did.
func IconButton(c *ui.Context, p IconButtonProps) ui.Element {
	t := theme.T(c)
	_, height, _, _ := buttonMetrics(t, p.Size)
	if p.Size == SizeSM {
		height = t.Size.HitTarget
	}
	e := ui.ButtonBase(c)
	if p.Disabled {
		e = e.Disabled(true)
	}
	st := StateOf(e)
	style := buttonStyle(t, p.Variant, st)
	e = style.apply(e)
	e = e.Width(height).Height(height).AlignItems(ui.Center).Justify(ui.Center).
		Radius(t.Radius.Control).Label(p.A11yName)
	e.Children(func() {
		Icon(c, IconProps{Name: p.Icon, Size: t.Size.IconMD, Color: style.fg})
	})
	return e
}
