package comp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/token"
)

const InputWidth float32 = 190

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

func elevation(e ui.Element, sh token.Shadow) ui.Element {
	if sh == (token.Shadow{}) {
		return e
	}
	return e.Style(s.Shadow(s.BoxShadow{X: sh.X, Y: sh.Y, Blur: sh.Blur, Spread: sh.Spread, Color: sh.Color}))
}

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

func buttonFg(t *token.Set, v Variant) s.Color {
	switch v {
	case Primary:
		return t.Color.Accent.OnSolid
	case Danger:
		return t.Color.Danger.OnSolid
	}
	return t.Color.Fg.Default
}

func heightForSize(t *token.Set, base float32, text token.TextStyle) float32 {
	need := text.Size*text.LineHeight + t.Space.Px8
	if need > base {
		return need
	}
	return base
}
