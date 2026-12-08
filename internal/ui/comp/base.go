package comp

import (
	"github.com/egoist/mygo/ui"
	"log"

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
	Color ui.Color
	// MaxLines truncates with an ellipsis. Zero means unlimited.
	MaxLines   int
	Selectable bool
}

func Text(c *ui.Context, p TextProps) ui.Element {
	t := theme.T(c)
	style := p.Style
	if style.Size == 0 {
		style = t.Text.Body
	}
	color := p.Color
	if color == (ui.Color{}) {
		color = t.Color.Fg.Default
	}
	e := styleText(ui.Text(c, p.Text), style).TextColor(color).MaxLines(p.MaxLines)
	if p.Selectable {
		e = e.Selectable()
	}
	return e
}

// styleText applies family, size, weight and line height. mygo has no family
// switch per element; the window font comes from the native theme, and code
// text overrides it where the Markdown and code views need it.
func styleText(e ui.Element, s token.TextStyle) ui.Element {
	return e.FontSize(s.Size).FontWeight(s.Weight).LineHeight(s.LineHeight)
}

type IconProps struct {
	Name  icon.Name
	Size  float32
	Color ui.Color
}

func Icon(c *ui.Context, p IconProps) ui.Element {
	t := theme.T(c)
	size := p.Size
	if size <= 0 {
		size = t.Size.IconMD
	}
	color := p.Color
	if color == (ui.Color{}) {
		color = t.Color.Fg.Muted
	}
	if icon.SVG(p.Name) == nil {
		return ui.Element{}
	}
	e := ui.Icon(c, icon.SVG(p.Name))
	return e.Width(size).Height(size).TextColor(color)
}

type DividerProps struct {
	// Vertical draws a hairline between side-by-side items.
	Vertical bool
	// Inset is how far the line starts from its container's start edge.
	Inset float32
}

func Divider(c *ui.Context, p DividerProps) ui.Element {
	t := theme.T(c)
	e := ui.Divider(c)
	if p.Vertical {
		return e.Width(t.Border.Default).MarginX(p.Inset).AlignSelf(ui.Stretch).Background(t.Color.Border.Subtle)
	}
	return e.Height(t.Border.Default).MarginY(p.Inset).Background(t.Color.Border.Subtle)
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

func Badge(c *ui.Context, p BadgeProps) ui.Element {
	t := theme.T(c)
	role := roleColors(t, p.Tone)
	if p.Dot {
		e := ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center)
		ui.Row(c).Width(6).Height(6).Radius(t.Radius.Pill).Background(role.Solid)
		styleText(ui.Text(c, p.Label), t.Text.Caption).TextColor(t.Color.Fg.Muted)
		return e
	}
	e := ui.Row(c).Gap(t.Space.Px4).AlignItems(ui.Center).
		Padding(t.Space.Px2, t.Space.Px6).Radius(t.Radius.Pill).
		Background(role.Subtle)
	styleText(ui.Text(c, p.Label), t.Text.Caption).TextColor(role.Fg)
	return e
}

type ChipProps struct {
	Label    string
	Icon     icon.Name
	Selected bool
	Disabled bool
	// OnRemove, when non-nil, shows a remove button.
	OnRemove func()
}

func Chip(c *ui.Context, p ChipProps) ui.Element {
	t := theme.T(c)
	e := ui.ButtonBase(c)
	e = e.Padding(t.Space.Px2, t.Space.Px8).Radius(t.Radius.Pill).
		Height(t.Size.ControlSM).Gap(t.Space.Px4).AlignItems(ui.Center)
	st := StateOf(e)
	switch {
	case p.Disabled:
		e = e.Background(t.Color.Bg.Sunken).TextColor(t.Color.Fg.Disabled)
	case p.Selected:
		e = e.Background(t.Color.Accent.Subtle).TextColor(t.Color.Accent.Fg)
	case st.Pressed:
		e = e.Background(t.Color.State.Pressed).TextColor(t.Color.Fg.Default)
	case st.Focused:
		e = e.Background(t.Color.State.Hover).TextColor(t.Color.Fg.Default).
			Border(t.Border.Default, t.Color.Border.Focus)
	case st.Hovered:
		e = e.Background(t.Color.State.Hover).TextColor(t.Color.Fg.Default)
	default:
		e = e.Background(t.Color.Bg.Sunken).TextColor(t.Color.Fg.Muted)
	}
	e.Children(func() {
		if p.Icon != "" {
			Icon(c, IconProps{Name: p.Icon, Size: t.Size.IconSM})
		}
		styleText(ui.Text(c, p.Label), t.Text.Caption)
		if p.OnRemove != nil {
			btn := IconButton(c, IconButtonProps{Icon: icon.Close, Size: SizeSM, A11yName: locales.DsRemove()})
			if btn.Clicked() {
				p.OnRemove()
			}
		}
	})
	return e
}

type KbdProps struct{ Keys string }

func Kbd(c *ui.Context, p KbdProps) ui.Element {
	t := theme.T(c)
	e := ui.Row(c).Padding(t.Space.Px2, t.Space.Px4).
		Radius(t.Space.Px4).Border(t.Border.Default, t.Color.Border.Default).
		Background(t.Color.Bg.Surface)
	styleText(ui.Text(c, p.Keys), t.Text.Caption).TextColor(t.Color.Fg.Muted)
	return e
}

type AvatarProps struct {
	Name  string
	Image *ui.Bitmap
	Size  float32
}

func Avatar(c *ui.Context, p AvatarProps) ui.Element {
	t := theme.T(c)
	size := p.Size
	if size <= 0 {
		size = t.Size.ControlMD
	}
	e := ui.Avatar(c, p.Name, p.Image)
	return e.Width(size).Height(size)
}

type SpinnerProps struct{ Size float32 }

// Spinner shows indeterminate progress. It keeps animating under Reduce
// Motion: mygo's Loop is exempt from that preference because it communicates
// that work is happening.
func Spinner(c *ui.Context, p SpinnerProps) ui.Element {
	t := theme.T(c)
	size := p.Size
	if size <= 0 {
		size = t.Size.IconMD
	}
	return ui.Spinner(c).Width(size).Height(size).TextColor(t.Color.Accent.Solid)
}

// noteMissingA11y logs once per control when a control with no visible label
// has no accessible name. Plan 4.7 makes A11yName required for icon-only
// controls; the warning is per element, so a 60fps frame does not repeat it.
func noteMissingA11y(e ui.Element, iconName, label, a11y string) {
	if a11y != "" || label != "" || iconName == "" {
		return
	}
	warned := ui.Local(e, "a11y-warned", func() bool { return false })
	if warned == nil || *warned {
		return
	}
	*warned = true
	log.Printf("comp: icon-only control %q has no A11yName", iconName)
}
