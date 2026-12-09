package theme_test

import (
	"math"
	"strings"
	"testing"
	"testing/fstest"

	s "github.com/egoist/mygo/style"

	"veylo/assets"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/token"
)

func builtinRegistry(t *testing.T) *theme.Registry {
	t.Helper()
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	return reg
}

func TestParseRejectsStructuralErrors(t *testing.T) {
	cases := map[string]string{
		"bad schema":  `{"schema":2,"id":"x","name":"X","variants":{"light":{}}}`,
		"bad id":      `{"schema":1,"id":"X Y","name":"X","variants":{"light":{}}}`,
		"no variants": `{"schema":1,"id":"x","name":"X","variants":{}}`,
		"bad variant": `{"schema":1,"id":"x","name":"X","variants":{"sepia":{}}}`,
		"unknown key": `{"schema":1,"id":"x","name":"X","variants":{"light":{"colors":{"bg.nope":"#000000"}}}}`,
		"bad color":   `{"schema":1,"id":"x","name":"X","variants":{"light":{"colors":{"bg.canvas":"blue"}}}}`,
		"bad seed":    `{"schema":1,"id":"x","name":"X","variants":{"light":{"seed":{"neutral":"#zzzzzz"}}}}`,
		"extra field": `{"schema":1,"id":"x","name":"X","variants":{"light":{}},"spacing":4}`,
	}
	for name, body := range cases {
		if _, err := theme.Parse([]byte(body)); err == nil {
			t.Errorf("%s: Parse succeeded, want error", name)
		}
	}
}

func TestParseAcceptsOneVariantTheme(t *testing.T) {
	f, err := theme.Parse([]byte(`{"schema":1,"id":"acme.night","name":"Night","variants":{"dark":{"seed":{"neutral":"#222222","accent":"#5e9fe8"}}}}`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if apps := f.Appearances(); len(apps) != 1 || apps[0] != token.Dark {
		t.Fatalf("Appearances = %v", apps)
	}
}

func TestBuiltinThemeLoadsAndLists(t *testing.T) {
	reg := builtinRegistry(t)
	list := reg.List()
	if len(list) != 1 {
		t.Fatalf("List = %+v", list)
	}
	if list[0].ID != theme.DefaultThemeID || !list[0].Builtin || !list[0].Light || !list[0].Dark {
		t.Fatalf("built-in info = %+v", list[0])
	}
}

func TestAddRejectsReservedID(t *testing.T) {
	reg := builtinRegistry(t)
	f := &theme.File{Schema: 1, ID: theme.DefaultThemeID, Name: "Impostor", Variants: map[string]theme.VariantFile{"light": {}}}
	if err := reg.Add(f); err == nil {
		t.Fatal("Add accepted a built-in ID")
	}
}

func TestRegistryFromFS(t *testing.T) {
	fsys := fstest.MapFS{
		"a.json": {Data: []byte(`{"schema":1,"id":"a","name":"A","variants":{"light":{"seed":{"neutral":"#777777","accent":"#0088ff"}}}}`)},
	}
	reg := theme.NewEmpty()
	if err := reg.Add(mustParse(t, fsys)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if _, ok := reg.Get("a"); !ok {
		t.Fatal("theme a not registered")
	}
	if err := reg.Remove("a"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, ok := reg.Get("a"); ok {
		t.Fatal("theme a still registered")
	}
}

func TestBuiltinLightMatchesDesign(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	res := r.Resolve(theme.Inputs{Mode: theme.ModeLight})
	set := res.Tokens
	checks := []struct {
		name string
		got  s.Color
		want string
	}{
		{"bg.canvas", set.Color.Bg.Canvas, "#ffffff"},
		{"bg.sunken", set.Color.Bg.Sunken, "#f4f4f4"},
		{"fg.default", set.Color.Fg.Default, "#2b2b2a"},
		{"fg.muted", set.Color.Fg.Muted, "#6b6a67"},
		{"border.default", set.Color.Border.Default, "#e0e0e0"},
		{"accent.solid", set.Color.Accent.Solid, "#006edc"},
		{"accent.onSolid", set.Color.Accent.OnSolid, "#fcfcfc"},
		{"fg.link", set.Color.Fg.Link, "#2e82d2"},
		{"selection", set.Color.Selection, "#c1e1ff"},
		{"scrollbar", set.Color.Scrollbar, "#e5e5e5"},
		{"close.hover", set.Color.CloseHover, "#c42b1c"},
	}
	for _, c := range checks {
		if got := hex(c.got); got != c.want {
			t.Errorf("%s = %s, want %s", c.name, got, c.want)
		}
	}
	if set.Fonts.UI != "Segoe UI" || set.Fonts.Code != "Consolas" {
		t.Errorf("fonts = %+v", set.Fonts)
	}
}

func TestBuiltinDarkMatchesDesign(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	res := r.Resolve(theme.Inputs{Mode: theme.ModeDark})
	set := res.Tokens
	checks := []struct {
		name string
		got  s.Color
		want string
	}{
		{"bg.canvas", set.Color.Bg.Canvas, "#181818"},
		{"bg.surface", set.Color.Bg.Surface, "#232323"},
		{"bg.raised", set.Color.Bg.Raised, "#2b2b2b"},
		{"fg.default", set.Color.Fg.Default, "#c3c3c3"},
		{"accent.solid", set.Color.Accent.Solid, "#5e9fe8"},
		{"accent.solidHover", set.Color.Accent.SolidHover, "#7ab2ee"},
		{"menu.surface", set.Color.Menu.Surface, "#2b2b2b"},
		{"selection", set.Color.Selection, "#384c5e"},
		{"close.hover", set.Color.CloseHover, "#c42b1c"},
	}
	for _, c := range checks {
		if got := hex(c.got); got != c.want {
			t.Errorf("%s = %s, want %s", c.name, got, c.want)
		}
	}
}

func TestModeAndSystemAppearance(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	if got := r.Resolve(theme.Inputs{Mode: theme.ModeSystem, SystemDark: true}).Tokens.Appearance; got != token.Dark {
		t.Fatalf("system dark resolved %v", got)
	}
	if got := r.Resolve(theme.Inputs{Mode: theme.ModeSystem, SystemDark: false}).Tokens.Appearance; got != token.Light {
		t.Fatalf("system light resolved %v", got)
	}
	if got := r.Resolve(theme.Inputs{Mode: theme.ModeLight, SystemDark: true}).Tokens.Appearance; got != token.Light {
		t.Fatalf("forced light resolved %v", got)
	}
}

func TestUnknownThemeFallsBackToBuiltin(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	res := r.Resolve(theme.Inputs{Mode: theme.ModeDark, DarkID: "missing.theme"})
	if res.ThemeID != theme.DefaultThemeID {
		t.Fatalf("ThemeID = %q", res.ThemeID)
	}
}

func TestResolveIsCachedByInputs(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	in := theme.Inputs{Mode: theme.ModeLight}
	a := r.Resolve(in)
	b := r.Resolve(in)
	if a != b {
		t.Fatal("identical inputs produced two resolutions")
	}
	c := r.Resolve(theme.Inputs{Mode: theme.ModeDark})
	if a == c {
		t.Fatal("different inputs shared a resolution")
	}
}

func TestTextScaleAndReduceMotion(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	in := theme.Inputs{Mode: theme.ModeLight}
	in.Prefs.TextScale = 1.5
	in.Prefs.ReduceMotion = true
	res := r.Resolve(in)
	if got := res.Tokens.Text.Body.Size; got != 21 {
		t.Fatalf("body size = %v, want 21", got)
	}
	if got := res.Tokens.Text.Prose.Size; got != 24 {
		t.Fatalf("prose size = %v, want 24", got)
	}
	if res.Tokens.Motion.Base != 0 || res.Tokens.Motion.Slow != 0 {
		t.Fatalf("motion not reduced: %+v", res.Tokens.Motion)
	}
}

func TestReduceTransparencyMakesOverlaysOpaque(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	in := theme.Inputs{Mode: theme.ModeDark}
	in.Prefs.ReduceTransparency = true
	set := r.Resolve(in).Tokens
	if set.Color.State.Hover.A != 255 || set.Color.Scrim.A != 255 {
		t.Fatalf("overlays still translucent: hover a=%d scrim a=%d", set.Color.State.Hover.A, set.Color.Scrim.A)
	}
}

func TestHighContrastLiftsBordersAndMutedText(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	normal := r.Resolve(theme.Inputs{Mode: theme.ModeLight})
	high := r.Resolve(theme.Inputs{Mode: theme.ModeLight, HighContrast: theme.HCOn})
	if high.Tokens.Contrast != token.High {
		t.Fatal("contrast not marked high")
	}
	if high.Native.FocusRingWidth <= normal.Native.FocusRingWidth {
		t.Fatalf("focus ring %v not wider than %v", high.Native.FocusRingWidth, normal.Native.FocusRingWidth)
	}
	if high.Tokens.Color.State.Hover.A != 255 {
		t.Fatal("high contrast kept a translucent state overlay")
	}
}

func TestFollowSystemAccent(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	in := theme.Inputs{Mode: theme.ModeLight, FollowSystemAccent: true}
	in.Prefs.Accent = s.RGB(200, 40, 120)
	withAccent := r.Resolve(in)
	plain := r.Resolve(theme.Inputs{Mode: theme.ModeLight})
	if hex(withAccent.Tokens.Color.Accent.Solid) == hex(plain.Tokens.Color.Accent.Solid) {
		t.Fatal("accent did not follow the system color")
	}
	if hex(withAccent.Tokens.Color.Selection) != hex(plain.Tokens.Color.Selection) {
		t.Fatalf("selection followed the system accent: %s, want %s",
			hex(withAccent.Tokens.Color.Selection), hex(plain.Tokens.Color.Selection))
	}
}

func TestEnforceContrastRepairsLowText(t *testing.T) {
	set := &token.Set{
		Color: token.Colors{
			Bg:     token.BgColors{Canvas: s.RGB(255, 255, 255), Surface: s.RGB(255, 255, 255)},
			Fg:     token.FgColors{Default: s.RGB(120, 120, 120), Muted: s.RGB(180, 180, 180), Subtle: s.RGB(150, 150, 150)},
			Border: token.BorderColors{Focus: s.RGB(200, 200, 200)},
		},
	}
	warnings := theme.EnforceContrast(set, false)
	if len(warnings) < 2 {
		t.Fatalf("warnings = %v", warnings)
	}
	for _, w := range warnings {
		if !strings.Contains(w, "contrast") {
			t.Fatalf("unhelpful warning %q", w)
		}
	}
	if contrast(set.Color.Fg.Muted, set.Color.Bg.Canvas) < theme.TextContrast {
		t.Fatal("muted text was not repaired")
	}
	if contrast(set.Color.Fg.Default, set.Color.Bg.Canvas) < theme.TextContrast {
		t.Fatal("default text was not repaired")
	}
}

func TestNativeThemeMapsTokens(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	res := r.Resolve(theme.Inputs{Mode: theme.ModeDark})
	n := res.Native
	if !n.Dark || n.Background != res.Tokens.Color.Bg.Canvas || n.Text != res.Tokens.Color.Fg.Default {
		t.Fatalf("native theme = %+v", n)
	}
	if n.Radius != res.Tokens.Radius.Control || n.FontSize != res.Tokens.Text.Body.Size {
		t.Fatalf("metrics = radius %v font %v", n.Radius, n.FontSize)
	}
}

func TestScopeStack(t *testing.T) {
	reg := builtinRegistry(t)
	r := theme.NewResolver(reg)
	light := r.Resolve(theme.Inputs{Mode: theme.ModeLight})
	dark := r.Resolve(theme.Inputs{Mode: theme.ModeDark})
	if theme.T() == nil {
		t.Fatal("T outside a scope returned nil")
	}
	theme.Enter(light)
	defer theme.Exit()
	if theme.Current() != light {
		t.Fatal("Enter did not set the current resolution")
	}
	seen := token.Light
	_ = theme.Scope(dark, func() {
		seen = theme.Current().Tokens.Appearance
	})
	if seen != token.Dark {
		t.Fatalf("nested scope appearance = %v", seen)
	}
	if theme.Current() != light {
		t.Fatal("nested scope did not restore the outer resolution")
	}
}

// hex renders a color as #rrggbb, or #rrggbbaa when it is not opaque.
func hex(c s.Color) string {
	const digits = "0123456789abcdef"
	b := []byte{'#',
		digits[c.R>>4], digits[c.R&0xf],
		digits[c.G>>4], digits[c.G&0xf],
		digits[c.B>>4], digits[c.B&0xf]}
	if c.A != 255 {
		b = append(b, digits[c.A>>4], digits[c.A&0xf])
	}
	return string(b)
}

// mustParse parses the single theme in fsys.
func mustParse(t *testing.T, fsys fstest.MapFS) *theme.File {
	t.Helper()
	f, err := theme.Parse(fsys["a.json"].Data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return f
}

// contrast duplicates the WCAG ratio for test assertions.
func contrast(a, b s.Color) float64 {
	lin := func(c s.Color) float64 {
		v := func(x uint8) float64 {
			f := float64(x) / 255
			if f <= 0.04045 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*v(c.R) + 0.7152*v(c.G) + 0.0722*v(c.B)
	}
	la, lb := lin(a), lin(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// TestHairlineIsOneDevicePixel checks that a border or rule is one device
// pixel wide at every display scale: the resolver divides one DIP by it, and
// the rasterizer rounds the product back to one.
func TestHairlineIsOneDevicePixel(t *testing.T) {
	r := theme.NewResolver(builtinRegistry(t))
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		res := r.Resolve(theme.Inputs{Mode: theme.ModeLight, Scale: scale})
		px := res.Tokens.Border.Hairline * scale
		if math.Abs(float64(px)-1) > 1e-4 {
			t.Errorf("scale %v: hairline %.4f DIP is %.4f device pixels, want 1", scale, res.Tokens.Border.Hairline, px)
		}
	}
}
