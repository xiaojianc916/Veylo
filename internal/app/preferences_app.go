package app

import (
	"context"
	"strings"

	"veylo/internal/base/setting"
	"veylo/internal/contract"
	"veylo/internal/features/preferences"
	"veylo/internal/ui/theme"
)

func (a *App) reloadAppearance() {
	a.prefState.Mode, a.prefState.Contrast, a.prefState.Follow = "system", "system", true
	if a.prefs != nil {
		if m, c, f, err := a.prefs.Appearance(context.Background()); err == nil {
			a.prefState.Mode, a.prefState.Contrast, a.prefState.Follow = m, c, f
		}
	}
	// The shell asks for these every frame, so cache them with the rest of the
	// appearance inputs instead of reading SQLite in a render.
	a.prefState.LightTheme = a.prefString(preferences.KeyLightTheme, theme.DefaultThemeID)
	a.prefState.DarkTheme = a.prefString(preferences.KeyDarkTheme, theme.DefaultThemeID)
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
		if a.themeRev != nil {
			a.themeRev.Update(func(n uint64) uint64 { return n + 1 })
		}
		if a.uiCtx != nil && a.uiZoom > 0 {
			a.uiCtx.SetZoom(a.uiZoom)
		}
	case key == preferences.KeyWorkspace:
		a.prefState.Workspace = a.prefString(preferences.KeyWorkspace, "")
		a.homeWorkspace = a.prefState.Workspace
	case key == preferences.KeyDefaultMode:
		// The settings page and the composer write the same key; keep the
		// cached home posture and the picker in step with either source.
		if mode := contract.Mode(a.prefString(preferences.KeyDefaultMode, "")); mode.Valid() {
			a.homeMode = mode
			if a.chat.Thread == "" {
				a.chat.View.Mode.Set(mode)
			}
		}
	case key == preferences.KeyShowArchived:
		a.showArchived.Set(a.prefBool(preferences.KeyShowArchived, false))
	case key == preferences.KeySlotPrefs:
		a.reloadSlotPreferences()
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

// reloadSlotPreferences applies the user's exclusive-slot picks (plan 4.8 rule
// 3). A malformed value is ignored: the deterministic order still applies.
func (a *App) reloadSlotPreferences() {
	if a.slots == nil {
		return
	}
	prefs := map[string]string{}
	if a.settingsStore != nil {
		if v, err := a.settingsStore.Effective(context.Background(), setting.Workspace{}, preferences.KeySlotPrefs); err == nil {
			switch m := v.(type) {
			case map[string]any:
				for k, raw := range m {
					if s, ok := raw.(string); ok && s != "" {
						prefs[k] = s
					}
				}
			case map[string]string:
				for k, s := range m {
					if s != "" {
						prefs[k] = s
					}
				}
			}
		}
	}
	a.slots.SetPreferences(prefs)
}
