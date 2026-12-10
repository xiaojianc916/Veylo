package comp

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/theme"
)

// ShineTextProps is one run of the swept text ZCode uses for work in
// progress: a gradient of the strong ink with a soft notch travelling across
// it every four seconds, as its animated-gradient-text does.
type ShineTextProps struct {
	Text string
	Size float32
	// Weight and LineHeight default to the row's own: regular at 1.5.
	Weight     int
	LineHeight float32
	Strong     style.Color
	Soft       style.Color
	// Period is one sweep; zero is ZCode's four seconds.
	Period time.Duration
}

// ShineText draws the text with the sweeping gradient ZCode paints over its
// running labels. The gradient sweeps a 300% wide box from right to left, so
// the colors are computed per rune from the text's own width: at 14 DIP the
// difference from a per-pixel gradient is under a glyph's width.
func ShineText(p ShineTextProps) ui.Element {
	t := theme.T()
	if p.Size <= 0 {
		p.Size = t.Text.Body.Size
	}
	if p.LineHeight <= 0 {
		p.LineHeight = 1.5
	}
	if p.Period <= 0 {
		p.Period = 4 * time.Second
	}
	if !p.Strong.IsSet() {
		p.Strong = t.Color.Fg.Default
	}
	if !p.Soft.IsSet() {
		p.Soft = t.Color.Fg.Default.Alpha(0.22)
	}
	attrs := style.Of(style.FontSize(p.Size), style.LineHeight(p.LineHeight), style.FontWeight(p.Weight))
	layout := ui.ShapeText(p.Text, attrs, 0)
	box := ui.Box().Style(
		style.Width(layout.Width), style.Height(layout.Height),
		style.NoShrink(true), style.Overflow(style.Visible),
	).Label(p.Text)
	var started time.Time
	box.Draw(func(pnt *ui.Painter, r ui.Rect) {
		if started.IsZero() {
			started = pnt.Now()
		}
		phase := 0.0
		if !pnt.ReduceMotion() {
			pnt.RepaintNext()
			phase = math.Mod(pnt.Now().Sub(started).Seconds()/p.Period.Seconds(), 1)
		}
		strong, soft := p.Strong, p.Soft
		width := layout.Width
		runes := len(layout.Runes)
		if width <= 0 || runes == 0 {
			return
		}
		// background-position runs 100% -> 0% -> 100%: the 300% wide gradient
		// starts two widths to the left at the first phase.
		origin := -2 * width * float32(math.Abs(1-2*phase))
		pnt.TextColored(layout, r.X, r.Y, strong, func(rune int) (style.Color, bool) {
			u := (float32(rune) + 0.5) / float32(runes)
			at := (u*width - origin) / (3 * width)
			switch {
			case at < 0.34 || at > 0.66:
				return strong, true
			case at < 0.5:
				return strong.Mix(soft, (at-0.34)/0.16), true
			default:
				return soft.Mix(strong, (at-0.5)/0.16), true
			}
		})
	})
	return box
}
