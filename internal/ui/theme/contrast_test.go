package theme_test

import (
	"math"
	"testing"

	"github.com/egoist/mygo/style"

	"veylo/assets"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

// TestBuiltinThemesMeetContrast enforces plan 4.3 on every built-in theme, in
// both appearances and with high contrast on and off: text is at least 4.5:1 on
// the surfaces it sits on, solid roles carry readable on-solid text, focus rings
// and subtle text reach 3:1.
func TestBuiltinThemesMeetContrast(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	resolver := theme.NewResolver(reg)
	for _, info := range reg.List() {
		for _, app := range []token.Appearance{token.Light, token.Dark} {
			for _, hc := range []theme.HCMode{theme.HCOff, theme.HCOn} {
				in := theme.Inputs{
					LightID: info.ID, DarkID: info.ID, HighContrast: hc,
					Mode: theme.ModeLight,
				}
				if app == token.Dark {
					in.Mode = theme.ModeDark
				}
				res := resolver.Resolve(in)
				set := res.Tokens
				if set.Appearance != app {
					t.Fatalf("%s: appearance = %v, want %v", info.ID, set.Appearance, app)
				}
				label := info.ID + "/" + appName(app) + "/" + hcName(hc)
				check := func(name string, fg, bg style.Color, want float64) {
					t.Helper()
					if got := ratio(fg, bg); got+0.01 < want {
						t.Errorf("%s: %s contrast %.2f < %.1f (%v on %v)", label, name, got, want, fg, bg)
					}
				}
				check("fg.default/bg.canvas", set.Color.Fg.Default, set.Color.Bg.Canvas, 4.5)
				check("fg.default/bg.surface", set.Color.Fg.Default, set.Color.Bg.Surface, 4.5)
				check("fg.muted/bg.canvas", set.Color.Fg.Muted, set.Color.Bg.Canvas, 4.5)
				check("fg.muted/bg.surface", set.Color.Fg.Muted, set.Color.Bg.Surface, 4.5)
				check("fg.subtle/bg.canvas", set.Color.Fg.Subtle, set.Color.Bg.Canvas, 3)
				check("border.focus/bg.canvas", set.Color.Border.Focus, set.Color.Bg.Canvas, 3)
				for _, role := range []struct {
					name string
					r    token.Role
				}{
					{"accent", set.Color.Accent}, {"danger", set.Color.Danger},
					{"warning", set.Color.Warning}, {"success", set.Color.Success},
					{"info", set.Color.Info},
				} {
					check(role.name+".onSolid", role.r.OnSolid, role.r.Solid, 4.5)
				}
			}
		}
	}
}

func appName(a token.Appearance) string {
	if a == token.Dark {
		return "dark"
	}
	return "light"
}

func hcName(m theme.HCMode) string {
	if m == theme.HCOn {
		return "hc"
	}
	return "normal"
}

// ratio is WCAG 2's contrast ratio between two opaque colors.
func ratio(a, b style.Color) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func luminance(c style.Color) float64 {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}
