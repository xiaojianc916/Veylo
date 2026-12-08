package theme

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/token"
)

// Native maps a token set onto mygo's ui.Theme so that mygo's own widgets
// (Markdown, text fields, scroll areas, menus) draw with the same colors and
// metrics as Veylo's components.
//
// It must not call WithPreferences or WithAccent: the resolver has already
// applied accessibility preferences, and doing it twice would double text
// scaling and motion removal.
func Native(s *token.Set) *ui.Theme {
	t := ui.LightTheme()
	if s.Appearance == token.Dark {
		t = ui.DarkTheme()
	}
	t.Dark = s.Appearance == token.Dark
	t.Background = s.Color.Bg.Canvas
	t.Surface = s.Color.Bg.Surface
	t.SurfaceHover = overState(s.Color.State.Hover, s.Color.Bg.Surface)
	t.SurfacePressed = overState(s.Color.State.Pressed, s.Color.Bg.Surface)
	t.Border = s.Color.Border.Default
	t.Text = s.Color.Fg.Default
	t.TextMuted = s.Color.Fg.Muted

	t.Accent = s.Color.Accent.Solid
	t.AccentHover = s.Color.Accent.SolidHover
	t.AccentPressed = s.Color.Accent.SolidPressed
	t.AccentText = s.Color.Accent.OnSolid
	t.InactiveAccent = s.Color.Accent.Solid
	t.Danger = s.Color.Danger.Solid
	t.Warning = s.Color.Warning.Solid
	t.Success = s.Color.Success.Solid
	t.Selection = s.Color.Selection
	t.Focus = s.Color.Border.Focus
	t.FocusRingWidth = defaultFocusRingWidth
	if s.Contrast == token.High {
		t.FocusRingWidth = 3
	}
	t.FocusRingOffset = 2
	t.Inverse = s.Color.Bg.Inverse
	t.InverseText = s.Color.Fg.OnInverse
	t.Scrollbar = s.Color.Scrollbar
	t.ScrollbarWidth = 5
	t.Radius = s.Radius.Control
	t.Spacing = 4
	t.FontSize = s.Text.Body.Size
	t.Font = s.Fonts.UI
	t.TooltipDelay = 600 * time.Millisecond
	return t
}

const defaultFocusRingWidth float32 = 2

// overState composites a translucent state color onto its background so the
// native theme, which has opaque hover faces, sees the color a user sees.
func overState(state, bg style.Color) style.Color {
	if state.A == 255 {
		return state
	}
	return over(state, bg)
}
