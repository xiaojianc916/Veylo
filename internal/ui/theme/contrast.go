package theme

import (
	"fmt"

	"github.com/egoist/mygo/style"

	"veylo/internal/ui/token"
)

// Contrast thresholds from the design system spec. They are WCAG 2.x ratios;
// the numbers live here so the loader, the tests and the documentation agree.
const (
	TextContrast   = 4.5 // body and muted text on the surfaces behind it
	SolidContrast  = 4.5 // text on a solid status fill
	FocusContrast  = 3.0 // the focus ring against the canvas
	SubtleContrast = 3.0 // non-critical secondary text
)

// EnforceContrast checks a freshly resolved set and repairs the tokens that
// miss their threshold, returning one warning per repair. Repairing keeps the
// theme usable; rejecting it would leave the user without the theme they
// installed. Structure and unknown keys are still fatal (see Parse).
func EnforceContrast(s *token.Set, high bool) []string {
	var warnings []string
	fix := func(name string, fg *style.Color, bg style.Color, ratio float64, surface string) {
		before := contrastRatio(*fg, bg)
		next, changed := ensureContrast(*fg, bg, ratio)
		if !changed {
			return
		}
		warnings = append(warnings, fmt.Sprintf("%s: contrast %.2f:1 on %s is below %.1f:1; raised to %.2f:1",
			name, before, surface, ratio, contrastRatio(next, bg)))
		*fg = next
	}

	surfaces := []struct {
		name string
		c    style.Color
	}{
		{"canvas", s.Color.Bg.Canvas},
		{"surface", s.Color.Bg.Surface},
	}
	for _, bg := range surfaces {
		fix("fg.default", &s.Color.Fg.Default, bg.c, TextContrast, bg.name)
		fix("fg.muted", &s.Color.Fg.Muted, bg.c, TextContrast, bg.name)
	}
	fix("fg.subtle", &s.Color.Fg.Subtle, s.Color.Bg.Canvas, SubtleContrast, "canvas")
	fix("border.focus", &s.Color.Border.Focus, s.Color.Bg.Canvas, FocusContrast, "canvas")

	roles := []struct {
		name string
		role *token.Role
	}{
		{"accent", &s.Color.Accent},
		{"danger", &s.Color.Danger},
		{"warning", &s.Color.Warning},
		{"success", &s.Color.Success},
		{"info", &s.Color.Info},
	}
	for _, r := range roles {
		fix(r.name+".onSolid", &r.role.OnSolid, r.role.Solid, SolidContrast, r.name+".solid")
	}

	if high {
		// The algorithm in applyHighContrastAlgorithm already widened the ring;
		// this keeps a theme's own high-contrast overrides honest too.
		fix("border.focus", &s.Color.Border.Focus, s.Color.Bg.Canvas, FocusContrast, "canvas")
	}
	return warnings
}
