// Package comp is the design system's component layer.
//
// Components expose a Props struct with a sensible zero value and return
// ui.Element, so callers keep layout modifiers and event handlers. Styling is
// a pure function of tokens, variant and state; hover, press, focus and
// disabled looks are style states, so the engine repaints them without the
// view running again. Interaction and accessibility come from mygo's Base
// elements.
package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/token"
)

// InputWidth is the smallest a text field or dropdown takes when its container
// hugs its contents. In a column it still fills the column; in a row it keeps
// the reference's 190 DIP control width instead of shrinking to its text.
const InputWidth float32 = 190

// blend asks what a translucent overlay looks like over base, for native
// widgets that need an opaque fill.
func blend(over, base s.Color) s.Color {
	if !over.IsSet() || over.A == 255 {
		return over
	}
	t := float32(over.A) / 255
	return s.RGBA(
		uint8(float32(over.R)*t+float32(base.R)*(1-t)),
		uint8(float32(over.G)*t+float32(base.G)*(1-t)),
		uint8(float32(over.B)*t+float32(base.B)*(1-t)),
		1,
	)
}

// elevation adds a token shadow to e.
func elevation(e ui.Element, sh token.Shadow) ui.Element {
	if sh == (token.Shadow{}) {
		return e
	}
	return e.Style(s.Shadow(s.BoxShadow{X: sh.X, Y: sh.Y, Blur: sh.Blur, Spread: sh.Spread, Color: sh.Color}))
}

// buttonAttrs is the whole visual matrix of a button: every variant in every
// state. It is a pure function so the matrix can be table-tested.
func buttonAttrs(t *token.Set, v Variant) []s.Attr {
	radius := s.Radius(t.Radius.Control)
	switch v {
	case Primary:
		return []s.Attr{
			s.Background(t.Color.Accent.Solid), s.TextColor(t.Color.Accent.OnSolid),
			s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Accent.Solid),
			radius,
			s.Hover(s.Background(t.Color.Accent.SolidHover)),
			s.Pressed(s.Background(t.Color.Accent.SolidPressed)),
			s.FocusVisible(s.BorderColor(t.Color.Border.Focus), s.BorderWidth(t.Border.Strong)),
			s.Disabled(s.Background(t.Color.Bg.Sunken), s.TextColor(t.Color.Fg.Disabled), s.BorderColor(t.Color.Border.Subtle)),
		}
	case Danger:
		return []s.Attr{
			s.Background(t.Color.Danger.Solid), s.TextColor(t.Color.Danger.OnSolid),
			s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Danger.Solid),
			radius,
			s.Hover(s.Background(t.Color.Danger.SolidHover)),
			s.Pressed(s.Background(t.Color.Danger.SolidPressed)),
			s.FocusVisible(s.BorderColor(t.Color.Border.Focus), s.BorderWidth(t.Border.Strong)),
			s.Disabled(s.Background(t.Color.Bg.Sunken), s.TextColor(t.Color.Fg.Disabled), s.BorderColor(t.Color.Border.Subtle)),
		}
	case Ghost:
		return []s.Attr{
			s.TextColor(t.Color.Fg.Default),
			radius,
			s.Hover(s.Background(t.Color.State.Hover)),
			s.Pressed(s.Background(t.Color.State.Pressed)),
			s.FocusVisible(s.BorderWidth(t.Border.Strong), s.BorderColor(t.Color.Border.Focus)),
			s.Disabled(s.Background(t.Color.Bg.Sunken), s.TextColor(t.Color.Fg.Disabled)),
		}
	}
	return []s.Attr{
		s.Background(t.Color.Bg.Surface), s.TextColor(t.Color.Fg.Default),
		s.BorderWidth(t.Border.Hairline), s.BorderColor(t.Color.Border.Default),
		radius,
		s.Hover(s.Background(blend(t.Color.State.Hover, t.Color.Bg.Surface))),
		s.Pressed(s.Background(blend(t.Color.State.Pressed, t.Color.Bg.Surface))),
		s.FocusVisible(s.BorderColor(t.Color.Border.Focus), s.BorderWidth(t.Border.Strong)),
		s.Disabled(s.Background(t.Color.Bg.Sunken), s.TextColor(t.Color.Fg.Disabled), s.BorderColor(t.Color.Border.Subtle)),
	}
}

// buttonFg is the ink a button's label and glyph take when no state applies.
func buttonFg(t *token.Set, v Variant) s.Color {
	switch v {
	case Primary:
		return t.Color.Accent.OnSolid
	case Danger:
		return t.Color.Danger.OnSolid
	}
	return t.Color.Fg.Default
}

// heightForSize returns the control height for a size, raised to fit scaled
// text: a large system text scale must not clip labels.
func heightForSize(t *token.Set, base float32, text token.TextStyle) float32 {
	need := text.Size*text.LineHeight + t.Space.Px8
	if need > base {
		return need
	}
	return base
}
