package app

import (
	"os"

	"veylo/internal/ui/theme"
)

// installedThemes remembers the IDs contributed by plugins, so a reload can
// remove a theme the plugin no longer ships instead of leaving it in the
// picker.
type installedThemes struct{ ids map[string]bool }

// syncPluginThemes loads the theme JSON files enabled plugins declare. Parsing
// validates every key and contrast pair; a bad file is skipped with a log line
// and never replaces the built-in theme.
func (a *App) syncPluginThemes() {
	if a.uiTheme == nil {
		return
	}
	reg := a.uiTheme.Registry()
	next := map[string]bool{}
	if a.plugins != nil {
		for _, path := range a.plugins.ThemeFiles() {
			data, err := os.ReadFile(path)
			if err != nil {
				a.logger.Warn("plugin theme unreadable", "path", path, "err", err)
				continue
			}
			file, err := theme.Parse(data)
			if err != nil {
				a.logger.Warn("plugin theme rejected", "path", path, "err", err)
				continue
			}
			if err := reg.Add(file); err != nil {
				a.logger.Warn("plugin theme rejected", "path", path, "err", err)
				continue
			}
			next[file.ID] = true
		}
	}
	for id := range a.pluginThemes.ids {
		if !next[id] {
			_ = reg.Remove(id)
		}
	}
	a.pluginThemes.ids = next
	a.invalidate()
}
