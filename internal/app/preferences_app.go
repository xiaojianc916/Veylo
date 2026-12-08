package app

import (
	"context"
	"strings"

	"veylo/internal/base/setting"
	"veylo/internal/features/preferences"
)

func (a *App) reloadAppearance() {
	a.prefState.Mode, a.prefState.Contrast, a.prefState.Follow = "system", "system", true
	if a.prefs != nil {
		if m, c, f, err := a.prefs.Appearance(context.Background()); err == nil {
			a.prefState.Mode, a.prefState.Contrast, a.prefState.Follow = m, c, f
		}
	}
	a.uiZoom = float32(a.prefFloat(preferences.KeyZoom, 1))
	a.prefState.Loaded = true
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

func (a *App) prefFloat(key string, def float64) float64 {
	if a.settingsStore == nil {
		return def
	}
	value, err := a.settingsStore.Effective(context.Background(), setting.Workspace{}, key)
	if err != nil {
		return def
	}
	if f, ok := value.(float64); ok {
		return f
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
