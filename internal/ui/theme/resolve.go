package theme

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/token"
)

// Mode is the user's appearance override.
type Mode uint8

const (
	ModeSystem Mode = iota
	ModeLight
	ModeDark
)

// HCMode is the user's high-contrast override.
type HCMode uint8

const (
	HCSystem HCMode = iota
	HCOn
	HCOff
)

// Inputs is everything that decides which tokens a frame uses. It is a value:
// the resolver is a pure function of it, which is what makes the pipeline
// testable step by step.
type Inputs struct {
	SystemDark         bool           // mygo.Theme.IsDark()
	Prefs              ui.Preferences // Context.Preferences()
	Mode               Mode
	LightID            string
	DarkID             string
	HighContrast       HCMode
	FollowSystemAccent bool
	RegistryRev        uint64
	// Scale is how many device pixels one DIP is (the display's scale times
	// the interface zoom). Zero means one, as a 1x display test renders. The
	// hairline border width follows it: one device pixel, whatever the scale.
	Scale float32
}

// Resolved is one immutable resolution result. Key identifies it; never use
// the *ui.Theme pointer as an identity.
type Resolved struct {
	Key      string
	ThemeID  string
	Tokens   *token.Set
	Native   *ui.Theme
	Warnings []string
}

type Resolver struct {
	reg *Registry

	mu    sync.Mutex
	cache map[string]*Resolved
	order []string
}

// CacheSize is the number of resolutions kept. Local variants (dock surfaces,
// theme previews) count too.
const CacheSize = 8

func NewResolver(reg *Registry) *Resolver {
	return &Resolver{reg: reg, cache: map[string]*Resolved{}}
}

// Registry returns the theme registry, for the settings UI.
func (r *Resolver) Registry() *Registry { return r.reg }

// Resolve returns the tokens and native theme for in. It is called once per
// frame; a cache hit costs one hash comparison.
func (r *Resolver) Resolve(in Inputs) *Resolved {
	if in.RegistryRev == 0 {
		in.RegistryRev = r.reg.Revision()
	}
	key := in.cacheKey()
	r.mu.Lock()
	if got, ok := r.cache[key]; ok {
		r.mu.Unlock()
		return got
	}
	r.mu.Unlock()

	res := r.resolveUncached(in)
	r.mu.Lock()
	if _, ok := r.cache[key]; !ok {
		r.cache[key] = res
		r.order = append(r.order, key)
		for len(r.order) > CacheSize {
			oldest := r.order[0]
			r.order = r.order[1:]
			delete(r.cache, oldest)
		}
	}
	r.mu.Unlock()
	return res
}

// ResolvePreview resolves one theme variant explicitly, for the theme gallery
// and the appearance page's live preview. It ignores the mode settings and
// uses the current system/accessibility state.
func (r *Resolver) ResolvePreview(id string, app token.Appearance, prefs ui.Preferences) *Resolved {
	in := Inputs{
		Prefs:              prefs,
		LightID:            id,
		DarkID:             id,
		FollowSystemAccent: false,
		RegistryRev:        r.reg.Revision(),
	}
	if app == token.Dark {
		in.Mode = ModeDark
	} else {
		in.Mode = ModeLight
	}
	// Distinguish previews of the same ID from the normal resolution.
	res := r.resolveUncached(in)
	res.Key = res.Key + "/preview"
	return res
}

// resolveUncached runs the pipeline: appearance, theme, derivation, reference
// contrast, accessibility preferences, native mapping.
func (r *Resolver) resolveUncached(in Inputs) *Resolved {
	app := appearanceFor(in)
	themeID := in.LightID
	if app == token.Dark {
		themeID = in.DarkID
	}
	if themeID == "" {
		themeID = DefaultThemeID
	}
	file := r.reg.fallbackFor(themeID, app)
	if file == nil {
		// The registry always has a built-in with both appearances, so this
		// only happens if a caller passed an empty registry.
		return &Resolved{Key: "empty", Tokens: &token.Set{}, Native: ui.LightTheme()}
	}

	contrast := token.Normal
	if highContrast(in) {
		contrast = token.High
	}
	set, err := buildSet(file, app, contrast)
	if err != nil {
		// A registry theme passed Parse, so this is a bug; fall back rather
		// than break the frame.
		set = &token.Set{Appearance: app, ID: file.ID}
	}
	// The desktop accent is applied before enforcement, so an accent the user
	// borrowed from the system is checked and repaired like every other color.
	followAccent(set, in)
	if in.Scale > 0 {
		set.Border.Hairline = 1 / in.Scale
	}
	warnings := EnforceContrast(set, contrast == token.High)
	applyTextScale(set, in.Prefs.TextScale)
	applyReduceMotion(set, in.Prefs.ReduceMotion)
	applyReduceTransparency(set, in.Prefs.ReduceTransparency)

	return &Resolved{
		Key:      in.cacheKey(),
		ThemeID:  file.ID,
		Tokens:   set,
		Native:   Native(set),
		Warnings: warnings,
	}
}

func appearanceFor(in Inputs) token.Appearance {
	switch in.Mode {
	case ModeLight:
		return token.Light
	case ModeDark:
		return token.Dark
	}
	if in.SystemDark {
		return token.Dark
	}
	return token.Light
}

func highContrast(in Inputs) bool {
	switch in.HighContrast {
	case HCOn:
		return true
	case HCOff:
		return false
	}
	return in.Prefs.HighContrast
}

// followAccent rebuilds the accent role from the desktop accent color when the
// user asked to follow it and the desktop reports one.
func followAccent(s *token.Set, in Inputs) {
	if !in.FollowSystemAccent || in.Prefs.Accent.A == 0 {
		return
	}
	seed := srgbToOklch(in.Prefs.Accent)
	scale := makeScale(seed, s.Appearance == token.Dark, 0.16)
	s.Color.Accent = roleFromScale(scale, s.Appearance)
	// Links and selected rows follow the accent so the interface does not mix
	// two accent hues. Text selection does not: it is product ink shared with
	// Poietica, a fixed slate that reads the same under every desktop accent.
	s.Color.Fg.Link = s.Color.Accent.Fg
	s.Color.State.Selected = s.Color.Accent.Subtle
}

// applyTextScale scales every text style. Sizes round to half a DIP so the
// resulting layout lands on device pixels on both 1x and 2x displays.
func applyTextScale(s *token.Set, scale float32) {
	if scale <= 0 || scale == 1 {
		return
	}
	styles := []*token.TextStyle{
		&s.Text.Caption, &s.Text.Micro, &s.Text.Label, &s.Text.Body, &s.Text.BodyStrong,
		&s.Text.Prose, &s.Text.Title, &s.Text.PageTitle, &s.Text.Heading,
		&s.Text.ModelLevel, &s.Text.ModelName, &s.Text.Code, &s.Text.CodeInline,
	}
	for _, st := range styles {
		st.Size = roundHalf(st.Size * scale)
		st.LineHeight = roundHalf(st.LineHeight * scale)
	}
}

func roundHalf(v float32) float32 {
	return float32(math.Round(float64(v)*2) / 2)
}

// applyReduceMotion zeroes animation durations. Looping indicators are
// separate: they show that work is happening and stay animated.
func applyReduceMotion(s *token.Set, reduce bool) {
	if !reduce {
		return
	}
	s.Motion.Fast = 0
	s.Motion.Base = 0
	s.Motion.Slow = 0
}

func applyReduceTransparency(s *token.Set, reduce bool) {
	if !reduce {
		return
	}
	surface := s.Color.Bg.Surface
	s.Color.State.Hover = over(s.Color.State.Hover, surface)
	s.Color.State.Pressed = over(s.Color.State.Pressed, surface)
	s.Color.State.Selected = over(s.Color.State.Selected, surface)
	s.Color.State.SelectedInactive = over(s.Color.State.SelectedInactive, surface)
	s.Color.Scrim = over(s.Color.Scrim, s.Color.Bg.Canvas)
	for _, role := range []*token.Role{
		&s.Color.Accent, &s.Color.Danger, &s.Color.Warning, &s.Color.Success, &s.Color.Info,
	} {
		role.Subtle = over(role.Subtle, surface)
		role.SubtleHover = over(role.SubtleHover, surface)
	}
}

// cacheKey is a stable hash of everything that affects the result.
func (in Inputs) cacheKey() string {
	var b strings.Builder
	fmt.Fprintf(&b, "mode=%d;sys=%t;hc=%d;light=%s;dark=%s;rev=%d;acc=%d,%d,%d,%d;rm=%t;rt=%t;p_hc=%t;ts=%.3f;fsa=%t;sc=%.3f",
		in.Mode, in.SystemDark, in.HighContrast, in.LightID, in.DarkID, in.RegistryRev,
		in.Prefs.Accent.R, in.Prefs.Accent.G, in.Prefs.Accent.B, in.Prefs.Accent.A,
		in.Prefs.ReduceMotion, in.Prefs.ReduceTransparency, in.Prefs.HighContrast,
		in.Prefs.TextScale, in.FollowSystemAccent, in.Scale)
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}
