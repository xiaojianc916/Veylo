package plugins

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed bundled
var bundledFS embed.FS

// SeedBundled copies the example plugins into dir the first time a version
// runs. Existing files are never overwritten, so edits survive upgrades.
func SeedBundled(dir, version string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	marker := filepath.Join(dir, ".bundled-version")
	if data, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(data)) == version {
		return nil
	}
	if err := copyBundled(dir); err != nil {
		return err
	}
	if err := os.WriteFile(marker, []byte(version+"\n"), 0o644); err != nil {
		return err
	}
	readme := filepath.Join(dir, "README.md")
	if _, err := os.Stat(readme); os.IsNotExist(err) {
		_ = os.WriteFile(readme, []byte(pluginsReadme), 0o644)
	}
	return nil
}

func copyBundled(dir string) error {
	return fs.WalkDir(bundledFS, "bundled", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel("bundled", path)
		if err != nil {
			return err
		}
		dest := filepath.Join(dir, rel)
		if _, err := os.Stat(dest); err == nil {
			return nil
		}
		data, err := bundledFS.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0o644)
	})
}

const pluginsReadme = `# Poietica plugins

Each subdirectory is one runtime plugin. Poietica loads them without
recompiling or restarting the app.

- ` + "`plugin.json`" + ` declares the plugin, its entry script and permissions.
- ` + "`main.js`" + ` runs in a sandboxed JavaScript VM (goja). It may only use the
  ` + "`host`" + ` object: threads, storage, tools, commands, events, notifications and
  declarative native panels.
- Click **Reload** on the Plugins page after editing, or wait for the file
  watcher (about two seconds).

See docs/PLUGINS.md in the source repository for the full API.
`
