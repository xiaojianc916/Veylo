package theme

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// oklch is a perceptual color: lightness 0..1, chroma 0..~0.4, hue in degrees.
// Seeds arrive as sRGB and every token is converted back to an ordinary
// ui.Color.
type oklch struct {
	L, C, H float64
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func srgbToOklch(c ui.Color) oklch {
	r := toLinear(float64(c.R) / 255)
	g := toLinear(float64(c.G) / 255)
	b := toLinear(float64(c.B) / 255)

	l := 0.4122214708*r + 0.5363325363*g + 0.0514459929*b
	m := 0.2119034982*r + 0.6806995451*g + 0.1073969566*b
	s := 0.0883024619*r + 0.2817188376*g + 0.6299787005*b

	l_, m_, s_ := cbrt(l), cbrt(m), cbrt(s)

	L := 0.2104542553*l_ + 0.7936177850*m_ - 0.0040720468*s_
	a := 1.9779984951*l_ - 2.4285922050*m_ + 0.4505937099*s_
	bb := 0.0259040371*l_ + 0.7827717662*m_ - 0.8086757660*s_

	C := math.Hypot(a, bb)
	H := math.Atan2(bb, a) * 180 / math.Pi
	if H < 0 {
		H += 360
	}
	return oklch{L: L, C: C, H: H}
}

// oklchToColor converts back to sRGB, clipping once at the end; an
// out-of-gamut seed simply loses a little chroma at the extremes of its scale.
func oklchToColor(v oklch) ui.Color {
	h := v.H * math.Pi / 180
	a := v.C * math.Cos(h)
	b := v.C * math.Sin(h)

	l_ := v.L + 0.3963377774*a + 0.2158037573*b
	m_ := v.L - 0.1055613458*a - 0.0638541728*b
	s_ := v.L - 0.0894841775*a - 1.2914855480*b

	l, m, s := l_*l_*l_, m_*m_*m_, s_*s_*s_

	r := 4.0767416621*l - 3.3077115913*m + 0.2309699292*s
	g := -1.2684380046*l + 2.6097574011*m - 0.3413193965*s
	bb := -0.0041960863*l - 0.7034186147*m + 1.7076147010*s

	return ui.RGB(toSRGB8(r), toSRGB8(g), toSRGB8(bb))
}

func toLinear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func toSRGB(c float64) float64 {
	c = clamp01(c)
	if c <= 0.0031308 {
		return 12.92 * c
	}
	return 1.055*math.Pow(c, 1/2.4) - 0.055
}

func toSRGB8(c float64) uint8 {
	return uint8(math.Round(toSRGB(c) * 255))
}

func cbrt(v float64) float64 {
	if v < 0 {
		return -math.Cbrt(-v)
	}
	return math.Cbrt(v)
}

// scaleLightness and scaleLightnessDark are the lightness curves of the
// twelve-step scales. Light steps 1-2 are backgrounds, 3-5 interaction fills,
// 6-8 borders, 9-10 solid fills, 11-12 text. Dark scales are designed
// separately rather than inverted.
func scaleLightness() [12]float64 {
	return [12]float64{
		0.995, 0.982, 0.963, 0.944, 0.924, 0.905, 0.874, 0.825,
		0.771, 0.728, 0.560, 0.320,
	}
}

func scaleLightnessDark() [12]float64 {
	return [12]float64{
		0.180, 0.214, 0.246, 0.272, 0.303, 0.338, 0.392, 0.462,
		0.575, 0.615, 0.800, 0.930,
	}
}

// scaleChroma scales the seed's chroma: near-neutral at both ends, strongest
// in the solid and text steps.
func scaleChroma() [12]float64 {
	return [12]float64{
		0.10, 0.16, 0.26, 0.36, 0.44, 0.52, 0.62, 0.74,
		0.92, 0.86, 0.42, 0.28,
	}
}

func makeScale(seed oklch, dark bool, maxChroma float64) [12]ui.Color {
	var out [12]ui.Color
	lightness := scaleLightness()
	if dark {
		lightness = scaleLightnessDark()
	}
	chroma := scaleChroma()
	for i := range out {
		c := seed.C * chroma[i]
		if c > maxChroma {
			c = maxChroma
		}
		out[i] = oklchToColor(oklch{L: lightness[i], C: c, H: seed.H})
	}
	return out
}

// contrastPick returns whichever of black or white reads better on bg.
func contrastPick(bg ui.Color) ui.Color {
	if relativeLuminance(bg) > 0.55 {
		return ui.RGB(17, 17, 17)
	}
	return ui.RGB(252, 252, 252)
}

// relativeLuminance is the WCAG 2.x luminance of an opaque color.
func relativeLuminance(c ui.Color) float64 {
	r := toLinear(float64(c.R) / 255)
	g := toLinear(float64(c.G) / 255)
	b := toLinear(float64(c.B) / 255)
	return 0.2126*r + 0.7152*g + 0.0722*b
}

// contrastRatio is the WCAG contrast ratio between two opaque colors.
func contrastRatio(a, b ui.Color) float64 {
	la := relativeLuminance(a)
	lb := relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// ensureContrast moves fg along the lightness axis toward black or white until
// it reaches ratio against bg, measuring translucent colors as they appear
// over bg. Alpha is preserved in the returned color; the caller decides
// whether to keep transparency.
func ensureContrast(fg, bg ui.Color, ratio float64) (ui.Color, bool) {
	measure := func(c ui.Color) float64 { return contrastRatio(over(c, bg), bg) }
	opaque := fg
	if fg.A != 255 {
		opaque = over(fg, bg)
	}
	if measure(fg) >= ratio {
		return fg, false
	}
	// Try both ends of the lightness axis: a light foreground on a mid-tone
	// fill needs to go darker, not lighter, so picking the end by the
	// background alone can leave a token unrepaired.
	try := func(target ui.Color) (ui.Color, bool) {
		base := srgbToOklch(opaque)
		end := srgbToOklch(target)
		for step := 1; step <= 20; step++ {
			t := float64(step) / 20
			cand := oklchToColor(oklch{
				L: base.L + (end.L-base.L)*t,
				C: base.C * (1 - t),
				H: base.H,
			})
			color := ui.Color{R: cand.R, G: cand.G, B: cand.B, A: fg.A}
			if measure(color) >= ratio {
				return color, true
			}
		}
		return ui.Color{}, false
	}
	if color, ok := try(ui.RGB(255, 255, 255)); ok {
		return color, true
	}
	if color, ok := try(ui.RGB(0, 0, 0)); ok {
		return color, true
	}
	// Neither endpoint reaches the ratio: return the closer one so a theme is
	// still usable and reported as a warning.
	light, _ := try(ui.RGB(255, 255, 255))
	dark, _ := try(ui.RGB(0, 0, 0))
	if measure(light) >= measure(dark) {
		return light, true
	}
	return dark, true
}

// mix blends a over b by t, keeping b's alpha.
func mix(a, b ui.Color, t float64) ui.Color {
	return ui.RGBA(
		uint8(math.Round(float64(a.R)*(1-t)+float64(b.R)*t)),
		uint8(math.Round(float64(a.G)*(1-t)+float64(b.G)*t)),
		uint8(math.Round(float64(a.B)*(1-t)+float64(b.B)*t)),
		float32(b.A)/255,
	)
}

// over composites a translucent fg over an opaque bg, producing an opaque
// color. It is how reduce-transparency turns overlays into fills.
func over(fg, bg ui.Color) ui.Color {
	a := float64(fg.A) / 255
	return ui.RGB(
		uint8(math.Round(float64(fg.R)*a+float64(bg.R)*(1-a))),
		uint8(math.Round(float64(fg.G)*a+float64(bg.G)*(1-a))),
		uint8(math.Round(float64(fg.B)*a+float64(bg.B)*(1-a))),
	)
}
