// Package paths defines Poietica's data-directory layout in one place.
//
// Nothing here reads the environment or calls into mygo: the composition root
// resolves the root directory (mygo.App.Path or POIETICA_DATA_DIR) and passes
// it to New. Every other module takes the subdirectory it owns from Layout, so
// there is exactly one description of what lives where.
package paths

import (
	"fmt"
	"path/filepath"

	"poietica/internal/kit/fsx"
)

// Layout is the set of directories and files the app owns under Root.
//
//	<root>/
//	├── poietica.db (+ -wal, -shm)
//	├── backups/
//	├── blobs/ab/cdef…            content-addressed store, two levels
//	├── shadow/<workspace-hash>/  shadow git repositories for rollback
//	├── plugins/<id>/<version>/   installed plugin packages
//	├── plugin-data/<id>/         plugin-private data
//	├── cache/wasm/               wazero compilation cache
//	├── secrets/                  encrypted values too large for the keychain
//	└── logs/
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

// New derives the layout for root. It does not touch the filesystem.
func New(root string) Layout {
	return Layout{
		Root:       root,
		DB:         filepath.Join(root, "poietica.db"),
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

// Ensure creates every directory in the layout. Call it once at startup,
// after the root has been resolved and before anything opens the database.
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

// LogFile returns the path of the main log file.
func (l Layout) LogFile() string { return filepath.Join(l.Logs, "poietica.log") }

// WindowKey is the stable key mygo uses to remember the main window's size and
// position across runs.
func (l Layout) WindowKey() string { return "poietica-main" }

// BlobPath returns the CAS path for a lowercase hex sha256 hash, splitting it
// into two levels so no directory grows beyond a few thousand entries.
// Hash length is not validated here; the caller owns the format.
func (l Layout) BlobPath(hash string) string {
	if len(hash) < 3 {
		return filepath.Join(l.Blobs, hash)
	}
	return filepath.Join(l.Blobs, hash[:2], hash[2:])
}

// WorkspaceHashDir returns the shadow-repository directory for a workspace,
// given a stable hash of its canonical path.
func (l Layout) WorkspaceHashDir(hash string) string {
	return filepath.Join(l.Shadow, hash)
}

// PluginDir returns the install directory of one plugin version.
func (l Layout) PluginDir(id, version string) string {
	return filepath.Join(l.Plugins, id, version)
}

// PluginDataDir returns the private data directory of a plugin.
func (l Layout) PluginDataDir(id string) string {
	return filepath.Join(l.PluginData, id)
}
