// Package comp is the design system's component layer.
//
// Every component follows the same contract: a Props struct whose zero value
// is a sensible default, a function that returns ui.Element so callers keep
// layout modifiers and event queries, and a pure style function of (tokens,
// variant, state). Interaction, focus and accessibility come from mygo's Base
// elements; components only decide how things look.
package comp

import (
	"github.com/egoist/mygo/ui"

	"poietica/internal/ui/token"
)

// State is the visual state of a control in this frame.
type State struct {
	Hovered  bool
	Pressed  bool
	Focused  bool
	Disabled bool
}

// StateOf reads the state from an element. Call it after building the Base,
// before styling.
func StateOf(e ui.Element) State {
	return State{
		Hovered:  e.Hovered(),
		Pressed:  e.Pressed(),
		Focused:  e.FocusVisible(),
		Disabled: e.IsDisabled(),
	}
}

// style is the computed look of one control.
type style struct {
	bg          ui.Color
	fg          ui.Color
	border      ui.Color
	borderWidth float32
	radius      float32
}

// apply writes s onto e. A zero background leaves the element transparent,
// which is what Ghost variants want.
func (s style) apply(e ui.Element) ui.Element {
	if s.bg.A != 0 || s.bg != (ui.Color{}) {
		e = e.Background(s.bg)
	}
	if s.fg != (ui.Color{}) {
		e = e.TextColor(s.fg)
	}
	if s.borderWidth > 0 && s.border != (ui.Color{}) {
		e = e.Border(s.borderWidth, s.border)
	} else {
		e = e.BorderWidth(0)
	}
	e = e.Radius(s.radius)
	return e
}

// blend asks what a translucent overlay looks like over base, for native
// widgets that need an opaque fill.
func blend(over, base ui.Color) ui.Color {
	if over.A == 255 {
		return over
	}
	t := float32(over.A) / 255
	return ui.RGBA(
		uint8(float32(over.R)*t+float32(base.R)*(1-t)),
		uint8(float32(over.G)*t+float32(base.G)*(1-t)),
		uint8(float32(over.B)*t+float32(base.B)*(1-t)),
		1,
	)
}

// elevation applies a shadow token to e.
func elevation(e ui.Element, sh token.Shadow) ui.Element {
	if sh == (token.Shadow{}) {
		return e
	}
	return e.Shadow(sh.X, sh.Y, sh.Blur, sh.Spread, sh.Color)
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
