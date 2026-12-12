package paths

import (
	"fmt"
	"path/filepath"

	"veylo/internal/kit/fsx"
)

type Layout struct {
	Root       string
	DB         string
	Backups    string
	Blobs      string
	Shadow     string
	Plugins    string
	PluginData string
	Cache      string
	CacheWASM  string
	Secrets    string
	Logs       string
}

func New(root string) Layout {
	return Layout{
		Root:       root,
		DB:         filepath.Join(root, "veylo.db"),
		Backups:    filepath.Join(root, "backups"),
		Blobs:      filepath.Join(root, "blobs"),
		Shadow:     filepath.Join(root, "shadow"),
		Plugins:    filepath.Join(root, "plugins"),
		PluginData: filepath.Join(root, "plugin-data"),
		Cache:      filepath.Join(root, "cache"),
		CacheWASM:  filepath.Join(root, "cache", "wasm"),
		Secrets:    filepath.Join(root, "secrets"),
		Logs:       filepath.Join(root, "logs"),
	}
}

func (l Layout) Ensure() error {
	for _, dir := range []string{
		l.Root, l.Backups, l.Blobs, l.Shadow, l.Plugins,
		l.PluginData, l.Cache, l.CacheWASM, l.Secrets, l.Logs,
	} {
		if err := fsx.EnsureDir(dir); err != nil {
			return fmt.Errorf("paths: %w", err)
		}
	}
	return nil
}

func (l Layout) LogFile() string { return filepath.Join(l.Logs, "veylo.log") }

func (l Layout) WindowKey() string { return "veylo-main" }

func (l Layout) BlobPath(hash string) string {
	if len(hash) < 3 {
		return filepath.Join(l.Blobs, hash)
	}
	return filepath.Join(l.Blobs, hash[:2], hash[2:])
}

func (l Layout) WorkspaceHashDir(hash string) string {
	return filepath.Join(l.Shadow, hash)
}

func (l Layout) PluginDir(id, version string) string {
	return filepath.Join(l.Plugins, id, version)
}

func (l Layout) PluginDataDir(id string) string {
	return filepath.Join(l.PluginData, id)
}
