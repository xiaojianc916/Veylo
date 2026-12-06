package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"poietica/internal/base/setting"
	"poietica/internal/features/preferences"
	"poietica/internal/ui/theme"
)

// reloadAppearance refreshes the cached appearance values.
func (a *App) reloadAppearance() {
	a.appearMode, a.appearContrast, a.appearFollow = "system", "system", true
	if a.prefs != nil {
		if m, c, f, err := a.prefs.Appearance(context.Background()); err == nil {
			a.appearMode, a.appearContrast, a.appearFollow = m, c, f
		}
	}
	a.appearLoaded = true
}

// preferencesChanged applies a setting the moment it is saved.
func (a *App) preferencesChanged(key string) {
	switch {
	case strings.HasPrefix(key, "appearance."):
		a.reloadAppearance()
		if a.win != nil {
			a.applyTheme()
		}
	case key == preferences.KeyShowArchived:
		a.showArchived = a.prefBool(preferences.KeyShowArchived, false)
	}
	a.invalidate()
}

// prefBool reads a boolean setting.
func (a *App) prefBool(key string, def bool) bool {
	if a.settingsStore != nil {
		if v, err := setting.GetBool(context.Background(), a.settingsStore, setting.Workspace{}, key); err == nil {
			return v
		}
	}
	return def
}

// prefString reads a string setting.
func (a *App) prefString(key, def string) string {
	if a.settingsStore != nil {
		if v, err := setting.GetString(context.Background(), a.settingsStore, setting.Workspace{}, key); err == nil {
			return v
		}
	}
	return def
}

// renderSettingsPage draws a feature-owned settings page. It reports false for
// a section no feature claims.
func (a *App) renderSettingsPage(c *ui.Context, section string) bool {
	if a.renderModelsSettingsPage(c, section) {
		return true
	}
	if a.renderIntegrationsPage(c, section) {
		return true
	}
	if a.prefs == nil || !preferences.Handles(section) {
		for _, page := range a.bundled {
			if page.Page(c, section) {
				return true
			}
		}
		return false
	}
	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs(c))
		theme.PushScope(res)
		defer theme.PopScope()
	}
	_ = a.prefs.Page(c, section)
	return true
}
