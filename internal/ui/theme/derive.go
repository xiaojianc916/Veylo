package theme

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/token"
)

// defaultSpace is the spacing scale shared by every theme. Themes cannot
// change it: spacing is product interaction design, not color.
func defaultSpace() token.Space {
	return token.Space{
		Px0: 0, Px2: 2, Px4: 4, Px6: 6, Px8: 8, Px12: 12, Px16: 16,
		Px20: 20, Px24: 24, Px32: 32, Px40: 40, Px48: 48, Px64: 64,
	}
}

func defaultRadii() token.Radii {
	return token.Radii{Control: 8, Card: 12, Panel: 16, Pill: 999}
}

func defaultSizes() token.Sizes {
	return token.Sizes{
		ControlSM: 28, ControlMD: 32, ControlLG: 40,
		IconSM: 14, IconMD: 16, IconLG: 22,
		HitTarget: 24,
	}
}

func defaultText() token.TextStyles {
	return token.TextStyles{
		Caption:    token.TextStyle{Size: 11, LineHeight: 1.35, Weight: 400, Family: token.UIFont},
		Micro:      token.TextStyle{Size: 12, LineHeight: 1.35, Weight: 400, Family: token.UIFont},
		Label:      token.TextStyle{Size: 12, LineHeight: 1.4, Weight: 500, Family: token.UIFont},
		Body:       token.TextStyle{Size: 14, LineHeight: 1.45, Weight: 400, Family: token.UIFont},
		BodyStrong: token.TextStyle{Size: 14, LineHeight: 1.45, Weight: 600, Family: token.UIFont},
		Prose:      token.TextStyle{Size: 16, LineHeight: 1.625, Weight: 400, Family: token.UIFont},
		Title:      token.TextStyle{Size: 16, LineHeight: 1.4, Weight: 600, Family: token.UIFont},
		Heading:    token.TextStyle{Size: 20, LineHeight: 1.3, Weight: 600, Family: token.UIFont},
		PageTitle:  token.TextStyle{Size: 19, LineHeight: 1.25, Weight: 640, Family: token.UIFont},
		ModelLevel: token.TextStyle{Size: 15, LineHeight: 1.2, Weight: 600, Family: token.UIFont},
		ModelName:  token.TextStyle{Size: 12, LineHeight: 1.2, Weight: 400, Family: token.UIFont},
		Code:       token.TextStyle{Size: 13, LineHeight: 1.5, Weight: 400, Family: token.CodeFont},
		CodeInline: token.TextStyle{Size: 13, LineHeight: 1.4, Weight: 400, Family: token.CodeFont},
	}
}

func defaultMotion() token.Motion {
	return token.Motion{
		Fast:       100 * time.Millisecond,
		Base:       150 * time.Millisecond,
		Slow:       200 * time.Millisecond,
		Standard:   ui.CubicBezier(0.2, 0.7, 0.3, 1),
		Emphasized: ui.CubicBezier(0.25, 0.1, 0.25, 1),
		Decelerate: ui.EaseOut,
	}
}

func defaultElevation(dark bool) token.Elevations {
	shadow := func(y, blur, spread float32, alpha float32) token.Shadow {
		return token.Shadow{Y: y, Blur: blur, Spread: spread, Color: style.RGBA(0, 0, 0, alpha)}
	}
	if dark {
		return token.Elevations{
			Raised:  shadow(2, 6, 0, 0.40),
			Overlay: shadow(8, 24, -6, 0.55),
			Modal:   shadow(16, 40, -10, 0.65),
		}
	}
	return token.Elevations{
		Raised:  shadow(1, 3, 0, 0.06),
		Overlay: shadow(8, 24, -6, 0.12),
		Modal:   shadow(16, 40, -10, 0.18),
	}
}

func defaultSyntax(app token.Appearance, c token.Colors) token.Syntax {
	if app == token.Dark {
		return token.Syntax{
			Background: c.Bg.Sunken, InlineBackground: c.Bg.Sunken, Foreground: c.Fg.Default,
			Keyword: style.Hex("#c792ea"), String: style.Hex("#c3e88d"), Number: style.Hex("#f78c6c"),
			Comment: style.Hex("#697098"), Function: style.Hex("#82aaff"), Type: style.Hex("#ffcb6b"),
			Variable: c.Fg.Default, Operator: style.Hex("#89ddff"), Punctuation: c.Fg.Muted,
			Tag: style.Hex("#f07178"), Attribute: style.Hex("#ffcb6b"), Constant: style.Hex("#f78c6c"),
			Heading: c.Fg.Default, Link: c.Fg.Link,
		}
	}
	return token.Syntax{
		Background: c.Bg.Sunken, InlineBackground: c.Bg.Sunken, Foreground: c.Fg.Default,
		Keyword: style.Hex("#a626a4"), String: style.Hex("#50a14f"), Number: style.Hex("#986801"),
		Comment: style.Hex("#a0a1a7"), Function: style.Hex("#4078f2"), Type: style.Hex("#c18401"),
		Variable: c.Fg.Default, Operator: style.Hex("#0184bc"), Punctuation: c.Fg.Muted,
		Tag: style.Hex("#e45649"), Attribute: style.Hex("#986801"), Constant: style.Hex("#986801"),
		Heading: c.Fg.Default, Link: c.Fg.Link,
	}
}

func defaultDiff(app token.Appearance) token.DiffColors {
	if app == token.Dark {
		return token.DiffColors{
			AddBg: style.Hex("#1b2f24"), DelBg: style.Hex("#3a1f22"),
			AddFg: style.Hex("#8fd9a8"), DelFg: style.Hex("#e8918a"),
			AddWord: style.Hex("#1f4733"), DelWord: style.Hex("#5a2a2e"),
			Gutter: style.Hex("#2a2a2a"),
		}
	}
	return token.DiffColors{
		AddBg: style.Hex("#e6ffec"), DelBg: style.Hex("#ffebe9"),
		AddFg: style.Hex("#116329"), DelFg: style.Hex("#a40e26"),
		AddWord: style.Hex("#abf2bc"), DelWord: style.Hex("#ffc1bc"),
		Gutter: style.Hex("#e6e6e6"),
	}
}

func defaultTerminal(app token.Appearance) token.ANSI {
	if app == token.Dark {
		return token.ANSI{
			Black: style.Hex("#1f1f1f"), Red: style.Hex("#e97366"), Green: style.Hex("#7ec699"),
			Yellow: style.Hex("#e5c07b"), Blue: style.Hex("#61afef"), Magenta: style.Hex("#c792ea"),
			Cyan: style.Hex("#56b6c2"), White: style.Hex("#c3c3c3"),
			BrightBlack: style.Hex("#4d4d4d"), BrightRed: style.Hex("#ff8a7d"), BrightGreen: style.Hex("#a3e0b4"),
			BrightYellow: style.Hex("#ffd18a"), BrightBlue: style.Hex("#82c4ff"), BrightMagenta: style.Hex("#e0b0ff"),
			BrightCyan: style.Hex("#82d6e0"), BrightWhite: style.Hex("#f0f0f0"),
			Foreground: style.Hex("#c3c3c3"), Background: style.Hex("#141414"), Cursor: style.Hex("#c3c3c3"),
		}
	}
	return token.ANSI{
		Black: style.Hex("#2b2b2a"), Red: style.Hex("#c42b1c"), Green: style.Hex("#2e7d32"),
		Yellow: style.Hex("#8a6d00"), Blue: style.Hex("#2e82d2"), Magenta: style.Hex("#8e24aa"),
		Cyan: style.Hex("#00796b"), White: style.Hex("#e0e0e0"),
		BrightBlack: style.Hex("#6b6a67"), BrightRed: style.Hex("#e53935"), BrightGreen: style.Hex("#43a047"),
		BrightYellow: style.Hex("#b8860b"), BrightBlue: style.Hex("#1e88e5"), BrightMagenta: style.Hex("#ab47bc"),
		BrightCyan: style.Hex("#00acc1"), BrightWhite: style.Hex("#ffffff"),
		Foreground: style.Hex("#2b2b2a"), Background: style.Hex("#ffffff"), Cursor: style.Hex("#2b2b2a"),
	}
}

func deriveColors(neutral, accent style.Color, app token.Appearance) token.Colors {
	n := makeScale(srgbToOklch(neutral), app == token.Dark, 0.03)
	a := makeScale(srgbToOklch(accent), app == token.Dark, 0.16)

	role := func(hue float64, maxChroma float64) token.Role {
		r := makeScale(oklch{L: 0.6, C: maxChroma, H: hue}, app == token.Dark, maxChroma)
		return roleFromScale(r, app)
	}

	var c token.Colors
	if app == token.Dark {
		c.Bg = token.BgColors{Canvas: n[0], Surface: n[1], Raised: n[1], Input: style.Hex("#2a2a2a"), Sunken: n[2], Shelf: style.Hex("#1f1f1f"), Chrome: n[1], Overlay: n[1], Inverse: n[11], InputHover: style.Hex("#3b3b3b")}
		c.Fg = token.FgColors{
			Default: n[11], Muted: n[10], Subtle: n[9],
			Disabled: n[10].Alpha(0.4), OnAccent: contrastPick(a[8]), OnInverse: n[0],
			Link:      a[10],
			Model:     style.RGBA(255, 255, 255, 0.72),
			ModelBand: style.RGBA(255, 255, 255, 0.42),
		}
		c.Border = token.BorderColors{Subtle: n[1], Default: n[3], Strong: n[5], Focus: a[8], Card: n[4], Divider: n[4]}
	} else {
		c.Bg = token.BgColors{Canvas: n[0], Surface: n[1], Raised: n[1], Input: n[0], Sunken: n[2], Shelf: n[2], Chrome: n[1], Overlay: n[1], Inverse: n[11], InputHover: style.Hex("#f2f2f3")}
		c.Fg = token.FgColors{
			Default: n[11], Muted: n[10], Subtle: n[9],
			Disabled: n[10].Alpha(0.4), OnAccent: contrastPick(a[8]), OnInverse: n[0],
			Link:      a[10],
			Model:     style.Hex("#61666b"),
			ModelBand: style.Hex("#adb2b8"),
		}
		c.Border = token.BorderColors{Subtle: n[4], Default: n[6], Strong: n[7], Focus: a[8], Card: n[4], Divider: n[4]}
	}
	c.Accent = roleFromScale(a, app)
	c.Danger = role(28, 0.20)
	c.Warning = role(75, 0.16)
	c.Success = role(145, 0.16)
	c.Info = role(255, 0.16)
	c.State = token.StateColors{
		Hover:            c.Fg.Default.Alpha(0.06),
		Pressed:          c.Fg.Default.Alpha(0.12),
		Selected:         c.Accent.Subtle,
		SelectedInactive: n[3],
	}
	// The model selector's palette. Its blue is the reference's own, not the
	// window accent: the level, rail fill and white thumb stay the same under
	// every desktop accent. The quiet inks and the rail face are the only
	// values the appearance swaps.
	c.Model = token.ModelColors{
		Level:     style.Hex("#339cff"),
		RailFace:  style.Hex("#e8e7e8"),
		Dot:       c.Fg.Default.Alpha(0.26),
		PassedDot: style.RGBA(255, 255, 255, 0.30),
		Thumb:     style.Hex("#ffffff"),
		ThumbEdge: style.RGBA(0, 0, 0, 0.08),
		ThumbLift: style.RGBA(0, 0, 0, 0.14),
		Name:      style.Hex("#6a6b6d"),
		Quiet:     style.Hex("#8d8e8f"),
		PanelEdge: style.Hex("#eaeae9"),
		PanelSeat: style.RGBA(0, 0, 0, 0.03),
		PanelLift: style.RGBA(0, 0, 0, 0.10),
	}
	if app == token.Dark {
		c.Model.RailFace = style.RGBA(255, 255, 255, 0.14)
		c.Model.ThumbLift = style.RGBA(0, 0, 0, 0.45)
		c.Model.Name = style.RGBA(255, 255, 255, 0.58)
		c.Model.Quiet = style.RGBA(255, 255, 255, 0.46)
		c.Model.PanelEdge = style.Hex("#2f2f2f")
		c.Model.PanelSeat = style.RGBA(0, 0, 0, 0.20)
		c.Model.PanelLift = style.RGBA(0, 0, 0, 0.40)
	}
	// Menu cards are opaque even in dark, where a popover is glass: the
	// reference keeps the options readable over whatever sits behind them.
	c.Menu = token.MenuColors{
		Surface: style.Hex("#ffffff"),
		Hover:   style.Hex("#f0f0f0"),
		Border:  style.Hex("#e6e6e6"),
		Line:    style.Hex("#f0f0f0"),
		Ink:     style.Hex("#0f1115"),
		Icon:    style.Hex("#353638"),
		Label:   style.Hex("#81858c"),
	}
	if app == token.Dark {
		c.Menu = token.MenuColors{
			Surface: style.Hex("#222222"),
			Hover:   style.Hex("#363636"),
			Border:  style.Hex("#414141"),
			Line:    style.Hex("#363636"),
			Ink:     style.Hex("#f9fafb"),
			Icon:    style.Hex("#ebeef2"),
			Label:   style.Hex("#adb2b8"),
		}
	}
	c.Selection = c.Accent.Subtle
	c.Scrim = style.RGBA(0, 0, 0, 0.32)
	if app == token.Dark {
		c.Scrim = style.RGBA(0, 0, 0, 0.55)
	}
	c.Scrollbar = n[3]
	c.Alert = style.Hex("#e46620")
	// The title bar's close control keeps the platform red in both appearances:
	// it is chrome, not a status, and users read it as the window control it is.
	c.CloseHover = style.Hex("#c42b1c")
	// A disabled accent control keeps the accent's hue at about a third of its
	// strength over the surface behind it.
	idleBase := c.Bg.Canvas
	if app == token.Dark {
		idleBase = c.Bg.Chrome
	}
	c.AccentIdle = idleBase.Mix(c.Accent.Solid, 0.35)
	return c
}

func roleFromScale(s [12]style.Color, app token.Appearance) token.Role {
	return token.Role{
		Solid:        s[8],
		SolidHover:   s[9],
		SolidPressed: s[7],
		OnSolid:      contrastPick(s[8]),
		Subtle:       s[1],
		SubtleHover:  s[2],
		Fg:           s[10],
		Border:       s[6],
	}
}

// buildSet derives a complete set for one theme variant, then applies the
// explicit overrides on top. It never consults preferences; those are applied
// later by the resolver.
func buildSet(f *File, app token.Appearance, contrast token.Contrast) (*token.Set, error) {
	variant, ok := f.Variant(app)
	if !ok {
		return nil, fmt.Errorf("theme %q has no %s variant", f.ID, app)
	}
	neutral := style.Hex("#6b6a67")
	accent := style.Hex("#5e9fe8")
	if variant.Seed.Neutral != "" {
		neutral, _ = parseColor(variant.Seed.Neutral)
	}
	if variant.Seed.Accent != "" {
		accent, _ = parseColor(variant.Seed.Accent)
	}
	set := &token.Set{
		ID:         f.ID,
		Appearance: app,
		Contrast:   contrast,
		Fonts:      token.Families{},
		Color:      deriveColors(neutral, accent, app),
		Text:       defaultText(),
		Space:      defaultSpace(),
		Radius:     defaultRadii(),
		Size:       defaultSizes(),
		Border:     token.BorderWidths{Hairline: 1, Default: 1, Strong: 2},
		Elevation:  defaultElevation(app == token.Dark),
		Motion:     defaultMotion(),
	}
	if f.Fonts != nil {
		set.Fonts = token.Families{UI: f.Fonts.UI, Code: f.Fonts.Code}
	}
	set.Syntax = defaultSyntax(app, set.Color)
	set.Diff = defaultDiff(app)
	set.Terminal = defaultTerminal(app)

	if err := applyOverrides(set, variant.Overrides); err != nil {
		return nil, fmt.Errorf("theme %q %s: %w", f.ID, app, err)
	}

	// High contrast: the theme's own overrides when provided, the algorithm
	// otherwise.
	if contrast == token.High {
		if hc, ok := f.HighContrast[app.String()]; ok {
			if err := applyOverrides(set, hc); err != nil {
				return nil, fmt.Errorf("theme %q %s highContrast: %w", f.ID, app, err)
			}
		} else {
			applyHighContrastAlgorithm(set)
		}
	}
	return set, nil
}

// applyHighContrastAlgorithm raises contrast without per-token overrides.
func applyHighContrastAlgorithm(s *token.Set) {
	bg := s.Color.Bg.Canvas
	s.Color.Fg.Muted, _ = ensureContrast(s.Color.Fg.Muted, bg, 7)
	s.Color.Border.Default, _ = ensureContrast(s.Color.Border.Default, bg, 4)
	s.Color.Border.Subtle = s.Color.Border.Default
	s.Color.Border.Strong, _ = ensureContrast(s.Color.Border.Strong, bg, 7)
	s.Color.Border.Focus, _ = ensureContrast(s.Color.Border.Focus, bg, 4.5)
	// Overlays become opaque fills, as ReduceTransparency does.
	s.Color.State.Hover = over(s.Color.State.Hover, s.Color.Bg.Surface)
	s.Color.State.Pressed = over(s.Color.State.Pressed, s.Color.Bg.Surface)
	s.Color.State.Selected = over(s.Color.State.Selected, s.Color.Bg.Surface)
	s.Color.State.SelectedInactive = over(s.Color.State.SelectedInactive, s.Color.Bg.Surface)
	s.Color.Scrim = over(s.Color.Scrim, bg)
	// Focus ring: wider and opaque (the width is mapped into ui.Theme later).
	s.Color.Border.Focus.A = 255
}

func applyOverrides(s *token.Set, o Overrides) error {
	colors, syntax, diff, terminal := overrideTargets()
	for key, value := range o.Colors {
		target, ok := colors[key]
		if !ok {
			return fmt.Errorf("unknown color token %q", key)
		}
		c, err := parseColor(value)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		*target(s) = c
	}
	for key, value := range o.Syntax {
		target, ok := syntax[key]
		if !ok {
			return fmt.Errorf("unknown syntax token %q", key)
		}
		c, err := parseColor(value)
		if err != nil {
			return fmt.Errorf("syntax.%s: %w", key, err)
		}
		*target(s) = c
	}
	for key, value := range o.Diff {
		target, ok := diff[key]
		if !ok {
			return fmt.Errorf("unknown diff token %q", key)
		}
		c, err := parseColor(value)
		if err != nil {
			return fmt.Errorf("diff.%s: %w", key, err)
		}
		*target(s) = c
	}
	for key, value := range o.Terminal {
		target, ok := terminal[key]
		if !ok {
			return fmt.Errorf("unknown terminal token %q", key)
		}
		c, err := parseColor(value)
		if err != nil {
			return fmt.Errorf("terminal.%s: %w", key, err)
		}
		*target(s) = c
	}
	return nil
}

// overrideTargets maps token paths to the field they set. Building the maps per
// call keeps them out of package state; themes load rarely.
func overrideTargets() (colors, syntax, diff, terminal map[string]func(*token.Set) *style.Color) {
	colors = map[string]func(*token.Set) *style.Color{
		"bg.canvas":     func(s *token.Set) *style.Color { return &s.Color.Bg.Canvas },
		"bg.surface":    func(s *token.Set) *style.Color { return &s.Color.Bg.Surface },
		"bg.raised":     func(s *token.Set) *style.Color { return &s.Color.Bg.Raised },
		"bg.input":      func(s *token.Set) *style.Color { return &s.Color.Bg.Input },
		"bg.sunken":     func(s *token.Set) *style.Color { return &s.Color.Bg.Sunken },
		"bg.shelf":      func(s *token.Set) *style.Color { return &s.Color.Bg.Shelf },
		"bg.chrome":     func(s *token.Set) *style.Color { return &s.Color.Bg.Chrome },
		"bg.overlay":    func(s *token.Set) *style.Color { return &s.Color.Bg.Overlay },
		"bg.inverse":    func(s *token.Set) *style.Color { return &s.Color.Bg.Inverse },
		"bg.inputHover": func(s *token.Set) *style.Color { return &s.Color.Bg.InputHover },

		"fg.default":   func(s *token.Set) *style.Color { return &s.Color.Fg.Default },
		"fg.muted":     func(s *token.Set) *style.Color { return &s.Color.Fg.Muted },
		"fg.subtle":    func(s *token.Set) *style.Color { return &s.Color.Fg.Subtle },
		"fg.disabled":  func(s *token.Set) *style.Color { return &s.Color.Fg.Disabled },
		"fg.onAccent":  func(s *token.Set) *style.Color { return &s.Color.Fg.OnAccent },
		"fg.onInverse": func(s *token.Set) *style.Color { return &s.Color.Fg.OnInverse },
		"fg.link":      func(s *token.Set) *style.Color { return &s.Color.Fg.Link },
		"fg.model":     func(s *token.Set) *style.Color { return &s.Color.Fg.Model },
		"fg.modelBand": func(s *token.Set) *style.Color { return &s.Color.Fg.ModelBand },

		"model.level":     func(s *token.Set) *style.Color { return &s.Color.Model.Level },
		"model.name":      func(s *token.Set) *style.Color { return &s.Color.Model.Name },
		"model.quiet":     func(s *token.Set) *style.Color { return &s.Color.Model.Quiet },
		"model.railFace":  func(s *token.Set) *style.Color { return &s.Color.Model.RailFace },
		"model.dot":       func(s *token.Set) *style.Color { return &s.Color.Model.Dot },
		"model.passedDot": func(s *token.Set) *style.Color { return &s.Color.Model.PassedDot },
		"model.thumb":     func(s *token.Set) *style.Color { return &s.Color.Model.Thumb },
		"model.thumbEdge": func(s *token.Set) *style.Color { return &s.Color.Model.ThumbEdge },
		"model.thumbLift": func(s *token.Set) *style.Color { return &s.Color.Model.ThumbLift },
		"model.panelEdge": func(s *token.Set) *style.Color { return &s.Color.Model.PanelEdge },
		"model.panelSeat": func(s *token.Set) *style.Color { return &s.Color.Model.PanelSeat },
		"model.panelLift": func(s *token.Set) *style.Color { return &s.Color.Model.PanelLift },

		"menu.surface": func(s *token.Set) *style.Color { return &s.Color.Menu.Surface },
		"menu.hover":   func(s *token.Set) *style.Color { return &s.Color.Menu.Hover },
		"menu.border":  func(s *token.Set) *style.Color { return &s.Color.Menu.Border },
		"menu.line":    func(s *token.Set) *style.Color { return &s.Color.Menu.Line },
		"menu.ink":     func(s *token.Set) *style.Color { return &s.Color.Menu.Ink },
		"menu.icon":    func(s *token.Set) *style.Color { return &s.Color.Menu.Icon },
		"menu.label":   func(s *token.Set) *style.Color { return &s.Color.Menu.Label },

		"border.default": func(s *token.Set) *style.Color { return &s.Color.Border.Default },
		"border.subtle":  func(s *token.Set) *style.Color { return &s.Color.Border.Subtle },
		"border.strong":  func(s *token.Set) *style.Color { return &s.Color.Border.Strong },
		"border.focus":   func(s *token.Set) *style.Color { return &s.Color.Border.Focus },
		"border.card":    func(s *token.Set) *style.Color { return &s.Color.Border.Card },
		"border.divider": func(s *token.Set) *style.Color { return &s.Color.Border.Divider },

		"state.hover":            func(s *token.Set) *style.Color { return &s.Color.State.Hover },
		"state.pressed":          func(s *token.Set) *style.Color { return &s.Color.State.Pressed },
		"state.selected":         func(s *token.Set) *style.Color { return &s.Color.State.Selected },
		"state.selectedInactive": func(s *token.Set) *style.Color { return &s.Color.State.SelectedInactive },

		"selection":   func(s *token.Set) *style.Color { return &s.Color.Selection },
		"scrim":       func(s *token.Set) *style.Color { return &s.Color.Scrim },
		"scrollbar":   func(s *token.Set) *style.Color { return &s.Color.Scrollbar },
		"alert":       func(s *token.Set) *style.Color { return &s.Color.Alert },
		"close.hover": func(s *token.Set) *style.Color { return &s.Color.CloseHover },
		"accent.idle": func(s *token.Set) *style.Color { return &s.Color.AccentIdle },
	}
	roleTargets := func(name string, get func(*token.Set) *token.Role) {
		colors[name+".solid"] = func(s *token.Set) *style.Color { return &get(s).Solid }
		colors[name+".solidHover"] = func(s *token.Set) *style.Color { return &get(s).SolidHover }
		colors[name+".solidPressed"] = func(s *token.Set) *style.Color { return &get(s).SolidPressed }
		colors[name+".onSolid"] = func(s *token.Set) *style.Color { return &get(s).OnSolid }
		colors[name+".subtle"] = func(s *token.Set) *style.Color { return &get(s).Subtle }
		colors[name+".subtleHover"] = func(s *token.Set) *style.Color { return &get(s).SubtleHover }
		colors[name+".fg"] = func(s *token.Set) *style.Color { return &get(s).Fg }
		colors[name+".border"] = func(s *token.Set) *style.Color { return &get(s).Border }
	}
	roleTargets("accent", func(s *token.Set) *token.Role { return &s.Color.Accent })
	roleTargets("danger", func(s *token.Set) *token.Role { return &s.Color.Danger })
	roleTargets("warning", func(s *token.Set) *token.Role { return &s.Color.Warning })
	roleTargets("success", func(s *token.Set) *token.Role { return &s.Color.Success })
	roleTargets("info", func(s *token.Set) *token.Role { return &s.Color.Info })

	syntax = map[string]func(*token.Set) *style.Color{
		"background":       func(s *token.Set) *style.Color { return &s.Syntax.Background },
		"inlineBackground": func(s *token.Set) *style.Color { return &s.Syntax.InlineBackground },
		"foreground":       func(s *token.Set) *style.Color { return &s.Syntax.Foreground },
		"keyword":          func(s *token.Set) *style.Color { return &s.Syntax.Keyword },
		"string":           func(s *token.Set) *style.Color { return &s.Syntax.String },
		"number":           func(s *token.Set) *style.Color { return &s.Syntax.Number },
		"comment":          func(s *token.Set) *style.Color { return &s.Syntax.Comment },
		"function":         func(s *token.Set) *style.Color { return &s.Syntax.Function },
		"type":             func(s *token.Set) *style.Color { return &s.Syntax.Type },
		"variable":         func(s *token.Set) *style.Color { return &s.Syntax.Variable },
		"operator":         func(s *token.Set) *style.Color { return &s.Syntax.Operator },
		"punctuation":      func(s *token.Set) *style.Color { return &s.Syntax.Punctuation },
		"tag":              func(s *token.Set) *style.Color { return &s.Syntax.Tag },
		"attribute":        func(s *token.Set) *style.Color { return &s.Syntax.Attribute },
		"constant":         func(s *token.Set) *style.Color { return &s.Syntax.Constant },
		"heading":          func(s *token.Set) *style.Color { return &s.Syntax.Heading },
		"link":             func(s *token.Set) *style.Color { return &s.Syntax.Link },
	}
	diff = map[string]func(*token.Set) *style.Color{
		"add.bg":   func(s *token.Set) *style.Color { return &s.Diff.AddBg },
		"del.bg":   func(s *token.Set) *style.Color { return &s.Diff.DelBg },
		"add.fg":   func(s *token.Set) *style.Color { return &s.Diff.AddFg },
		"del.fg":   func(s *token.Set) *style.Color { return &s.Diff.DelFg },
		"add.word": func(s *token.Set) *style.Color { return &s.Diff.AddWord },
		"del.word": func(s *token.Set) *style.Color { return &s.Diff.DelWord },
		"gutter":   func(s *token.Set) *style.Color { return &s.Diff.Gutter },
	}
	terminal = map[string]func(*token.Set) *style.Color{
		"black":         func(s *token.Set) *style.Color { return &s.Terminal.Black },
		"red":           func(s *token.Set) *style.Color { return &s.Terminal.Red },
		"green":         func(s *token.Set) *style.Color { return &s.Terminal.Green },
		"yellow":        func(s *token.Set) *style.Color { return &s.Terminal.Yellow },
		"blue":          func(s *token.Set) *style.Color { return &s.Terminal.Blue },
		"magenta":       func(s *token.Set) *style.Color { return &s.Terminal.Magenta },
		"cyan":          func(s *token.Set) *style.Color { return &s.Terminal.Cyan },
		"white":         func(s *token.Set) *style.Color { return &s.Terminal.White },
		"brightBlack":   func(s *token.Set) *style.Color { return &s.Terminal.BrightBlack },
		"brightRed":     func(s *token.Set) *style.Color { return &s.Terminal.BrightRed },
		"brightGreen":   func(s *token.Set) *style.Color { return &s.Terminal.BrightGreen },
		"brightYellow":  func(s *token.Set) *style.Color { return &s.Terminal.BrightYellow },
		"brightBlue":    func(s *token.Set) *style.Color { return &s.Terminal.BrightBlue },
		"brightMagenta": func(s *token.Set) *style.Color { return &s.Terminal.BrightMagenta },
		"brightCyan":    func(s *token.Set) *style.Color { return &s.Terminal.BrightCyan },
		"brightWhite":   func(s *token.Set) *style.Color { return &s.Terminal.BrightWhite },
		"foreground":    func(s *token.Set) *style.Color { return &s.Terminal.Foreground },
		"background":    func(s *token.Set) *style.Color { return &s.Terminal.Background },
		"cursor":        func(s *token.Set) *style.Color { return &s.Terminal.Cursor },
	}
	return colors, syntax, diff, terminal
}
