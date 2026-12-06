package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"veylo/internal/base/setting"
	"veylo/internal/features/preferences"
	"veylo/internal/ui/theme"
)

func (a *App) reloadAppearance() {
	a.appearMode, a.appearContrast, a.appearFollow = "system", "system", true
	if a.prefs != nil {
		if m, c, f, err := a.prefs.Appearance(context.Background()); err == nil {
			a.appearMode, a.appearContrast, a.appearFollow = m, c, f
		}
	}
	a.appearLoaded = true
}

// preferencesChanged applies a setting as soon as it is saved.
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

func (a *App) prefBool(key string, def bool) bool {
	if a.settingsStore != nil {
		if v, err := setting.GetBool(context.Background(), a.settingsStore, setting.Workspace{}, key); err == nil {
			return v
		}
	}
	return def
}

func (a *App) prefString(key, def string) string {
	if a.settingsStore != nil {
		if v, err := setting.GetString(context.Background(), a.settingsStore, setting.Workspace{}, key); err == nil {
			return v
		}
	}
	return def
}

// renderSettingsPage draws a feature-owned settings page and reports false for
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
