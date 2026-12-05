package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"poietica/internal/base/setting"
	"poietica/internal/features/preferences"
	"poietica/internal/ui/theme"
)

// legacyPreferences adapts the old settings table for the one-time import.
type legacyPreferences struct{ a *App }

// LegacySetting implements preferences.LegacySettings.
func (l legacyPreferences) LegacySetting(key string) (string, bool) {
	return l.a.store.GetSetting(key)
}

// preferencesChanged applies a setting the moment it is saved.
func (a *App) preferencesChanged(key string) {
	switch {
	case strings.HasPrefix(key, "appearance."):
		if a.win != nil {
			a.applyTheme()
		}
	case key == preferences.KeyShowArchived:
		a.showArchived = a.prefBool(preferences.KeyShowArchived, "ui.show_archived", false)
	}
	a.invalidate()
}

// prefBool reads a migrated setting, falling back to the legacy store during
// the transition.
func (a *App) prefBool(key, legacyKey string, def bool) bool {
	if a.settingsStore != nil {
		if v, err := setting.GetBool(context.Background(), a.settingsStore, setting.Workspace{}, key); err == nil {
			return v
		}
	}
	return a.settingBool(legacyKey, def)
}

// prefString reads a migrated string setting.
func (a *App) prefString(key, legacyKey, def string) string {
	if a.settingsStore != nil {
		if v, err := setting.GetString(context.Background(), a.settingsStore, setting.Workspace{}, key); err == nil {
			return v
		}
	}
	if v, ok := a.store.GetSetting(legacyKey); ok {
		return v
	}
	return def
}

// renderSettingsPage draws a migrated settings page. It reports false for a
// section this build has not migrated, so the caller can use the legacy page.
func (a *App) renderSettingsPage(c *ui.Context, section string) bool {
	if a.renderIntegrationsPage(c, section) {
		return true
	}
	if a.prefs == nil || !preferences.Handles(section) {
		return false
	}
	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs(c))
		theme.Enter(res)
		defer theme.Exit()
	}
	_ = a.prefs.Page(c, section)
	return true
}
