// Package host runs plugins: it discovers packages, validates manifests, keeps
// the enabled/consent state, activates wasm lazily, and turns contributions
// into tools, commands, panels, hooks, settings and theme/skill/agent paths.
//
// The package is headless. It never touches the UI: a panel is a declarative
// tree and a slot contribution is data, so automation and tests can run plugins
// without a window. plugin/view turns that data into widgets.
package host

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tool"
	"veylo/internal/base/db"
	"veylo/internal/plugin/grant"
	"veylo/internal/plugin/manifest"
	"veylo/internal/plugin/wasm"
	sdk "veylo/sdk/api"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migrations returns this package's tables.
func Migrations() []db.Migration {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		panic(err)
	}
	var out []db.Migration
	for _, e := range entries {
		data, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			panic(err)
		}
		out = append(out, db.Migration{
			Module: "plugin_host", Version: len(out) + 1, Name: e.Name(), SQL: string(data),
		})
	}
	return out
}

// Priority orders the mailbox: a tool call the agent is waiting on outranks a
// panel render, which outranks a background event.
type Priority uint8

const (
	// PriorityTool is a call the agent blocks on.
	PriorityTool Priority = iota
	// PriorityPanel is a UI interaction.
	PriorityPanel
	// PriorityBackground is an event or scheduled work.
	PriorityBackground
)

// Plugin is one discovered package as the management surface sees it.
type Plugin struct {
	ID          string
	Name        string
	Version     string
	Description string
	Author      string
	Permissions []string
	Enabled     bool
	Loaded      bool
	Official    bool
	Tools       int
	Commands    int
	Panels      int
	Dir         string
	Error       string
	// NeedsConsent lists permissions this version adds that the user has not
	// approved. A plugin with pending permissions does not run.
	NeedsConsent []string
	// SettingsKeys are the settings the manifest declares.
	SettingsKeys []string
}

// Command is one command a plugin contributes.
type Command struct {
	PluginID string
	ID       string
	Title    string
}

// Panel is one panel a plugin contributes to a slot.
type Panel struct {
	PluginID string
	ID       string
	Slot     string
	Title    string
	Group    string
	Rank     int
	When     string
}

// Diagnostic explains a rejected package or contribution.
type Diagnostic struct {
	PluginID string
	Message  string
}

// Sessions is the session service a plugin may read and write under the
// sessions permissions.
type Sessions interface {
	List(limit int) ([]sdk.SessionSummary, error)
	Get(id string) (*sdk.SessionGetResult, error)
	Send(req sdk.SessionSendRequest) (string, error)
}

// Options configure a Host.
type Options struct {
	// Dir is the plugins directory, normally <data>/plugins.
	Dir string
	// DataDir is the app data directory; per-plugin storage lives below it.
	DataDir string
	// CacheDir holds compiled wasm code.
	CacheDir string
	// AppVersion is checked against each manifest's engines.veylo.
	AppVersion string
	// ValidateWhen compiles a manifest's When expression; the composition root
	// passes the slot registry's compiler so both agree on the grammar.
	ValidateWhen func(string) error
	// Tools is the registry plugin tools are added to and removed from.
	Tools  *tool.Registry
	Logger *slog.Logger
	// Timeout is one call's deadline; zero uses the wasm default.
	Timeout time.Duration
	// MaxMemoryPages caps one instance's memory.
	MaxMemoryPages uint32
	// WatchInterval enables reloading a plugin whose files changed; zero
	// disables the watcher.
	WatchInterval time.Duration
}

// Deps are the host's collaborators.
type Deps struct {
	// Grants records consent; nil means every plugin is treated as unapproved.
	Grants *grant.Store
	// Settings returns a plugin's declared setting values.
	Settings func(pluginID string) map[string]any
	// Secrets reads a plugin's secret; nil disables the secrets host function.
	Secrets func(pluginID, key string) (string, bool, error)
	// Sessions serves the sessions host functions.
	Sessions Sessions
	// Notify raises a system notification; nil disables the notify function.
	Notify func(title, body string)
	// Emit receives a plugin-defined event; nil drops them.
	Emit func(pluginID, name string, payload []byte)
	// PutBlob stores a tool result artifact; nil drops artifacts.
	PutBlob func(data []byte, name, mime string) (core.ArtifactRef, error)
	// Workspace returns the active workspace root for tool calls and host
	// functions.
	Workspace func() string
	// OnChanged runs after any contribution set changes, so the shell can
	// refresh tools, commands and panels.
	OnChanged func()
	// PanelInvalidated asks the UI to re-render a panel.
	PanelInvalidated func(pluginID, panel string)
}

// Host owns the plugins.
type Host struct {
	opts Options
	deps Deps
	db   *db.DB
	wasm *wasm.Runtime
	kv   *kvStore

	mu      sync.RWMutex
	plugins map[string]*entry
	order   []string
	diags   []Diagnostic
	// registered is the set of plugin tool IDs currently in the registry, so a
	// reload or an uninstall removes exactly what it added.
	registered map[tool.ID]bool

	watchCancel context.CancelFunc
	watchDone   chan struct{}
}

// entry is one plugin's host-side state. The worker owns the instance; every
// other field is guarded by Host.mu.
type entry struct {
	man          *manifest.Plugin
	enabled      bool
	loaded       bool
	errMsg       string
	failures     int
	needsConsent []string
	worker       *worker
	tools        []tool.ID
	hooks        []hookSpec
	// mtime is the newest modification time of the package, for the watcher.
	mtime time.Time
}

// hookSpec remembers a plugin hook so it can be rebuilt after a reload.
type hookSpec struct {
	event string
}

// New opens the host database, loads the wasm runtime and discovers packages.
func New(o Options, deps Deps, database *db.DB) (*Host, error) {
	if o.Dir == "" {
		return nil, errors.New("plugin host: no plugin directory")
	}
	if o.DataDir == "" {
		return nil, errors.New("plugin host: no data directory")
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.CacheDir == "" {
		o.CacheDir = filepath.Join(o.DataDir, "cache", "wasm")
	}
	if o.Tools == nil {
		// A host without an agent registry still loads plugins; its tools just
		// have nowhere to register.
		o.Tools = tool.NewRegistry()
	}
	rt, err := wasm.New(wasm.Options{
		CacheDir: o.CacheDir, MaxMemoryPages: o.MaxMemoryPages, Timeout: o.Timeout,
	})
	if err != nil {
		return nil, err
	}
	h := &Host{
		opts: o, deps: deps, db: database, wasm: rt,
		kv:         &kvStore{db: database},
		plugins:    map[string]*entry{},
		registered: map[tool.ID]bool{},
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		rt.Close()
		return nil, fmt.Errorf("plugin host: %w", err)
	}
	if err := h.discover(); err != nil {
		rt.Close()
		return nil, err
	}
	return h, nil
}

// Close stops the watcher, deactivates every plugin and releases the compiled
// cache.
func (h *Host) Close() error {
	h.stopWatcher()
	h.mu.Lock()
	workers := make([]*worker, 0, len(h.plugins))
	for _, e := range h.plugins {
		if e.worker != nil {
			workers = append(workers, e.worker)
			e.worker = nil
		}
		e.loaded = false
	}
	h.mu.Unlock()
	for _, w := range workers {
		w.close()
	}
	return h.wasm.Close()
}

// Start launches the file watcher when it is enabled.
func (h *Host) Start(ctx context.Context) error {
	if h.opts.WatchInterval <= 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	h.watchCancel = cancel
	h.watchDone = make(chan struct{})
	go h.watch(ctx)
	return nil
}

// stopWatcher stops the file watcher and waits for it.
func (h *Host) stopWatcher() {
	if h.watchCancel == nil {
		return
	}
	h.watchCancel()
	<-h.watchDone
	h.watchCancel = nil
}

// Dir returns the plugins directory.
func (h *Host) Dir() string { return h.opts.Dir }

// discover reads every package directory, validates its manifest and applies
// the persisted enabled state and the consent record.
func (h *Host) discover() error {
	entries, err := os.ReadDir(h.opts.Dir)
	if err != nil {
		return fmt.Errorf("plugin host: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		dir := filepath.Join(h.opts.Dir, name)
		h.loadDir(dir)
	}
	h.refreshContributions()
	return nil
}

// loadDir validates one package and adds it to the table. Invalid packages are
// reported as diagnostics instead of failing discovery: one broken plugin must
// not hide the rest.
func (h *Host) loadDir(dir string) {
	man, err := manifest.Load(dir, manifest.Options{
		SupportedAPI: sdk.Version,
		AppVersion:   h.opts.AppVersion,
		PublicSlots:  sdk.PublicSlots,
		ValidateWhen: h.opts.ValidateWhen,
	})
	if err != nil {
		h.mu.Lock()
		h.diags = append(h.diags, Diagnostic{PluginID: filepath.Base(dir), Message: err.Error()})
		h.mu.Unlock()
		if man != nil && man.ID != "" {
			h.mu.Lock()
			if _, exists := h.plugins[man.ID]; !exists {
				h.plugins[man.ID] = &entry{man: man, errMsg: err.Error()}
				h.order = append(h.order, man.ID)
			}
			h.mu.Unlock()
		}
		return
	}
	enabled, err := h.kv.enabled(man.ID)
	if err != nil {
		enabled = true
	}
	pending := []string(nil)
	if h.deps.Grants != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		pending, _ = h.deps.Grants.Pending(ctx, man.ID, man.Version, man.Permissions)
		cancel()
	} else {
		pending = append([]string(nil), man.Permissions...)
	}
	h.mu.Lock()
	if _, exists := h.plugins[man.ID]; exists {
		h.mu.Unlock()
		h.diags = append(h.diags, Diagnostic{PluginID: man.ID, Message: "a second package with this id is ignored: " + dir})
		return
	}
	h.plugins[man.ID] = &entry{
		man: man, enabled: enabled, needsConsent: pending, mtime: newestModTime(dir),
		hooks: manifestHooks(man),
	}
	h.order = append(h.order, man.ID)
	h.mu.Unlock()
}

// manifestHooks lists the hook events a manifest subscribes to.
func manifestHooks(man *manifest.Plugin) []hookSpec {
	out := make([]hookSpec, 0, len(man.Contributes.Hooks))
	for _, event := range man.Contributes.Hooks {
		out = append(out, hookSpec{event: event})
	}
	return out
}

// newestModTime returns the newest modification time under dir, which the
// watcher compares to detect a changed package.
func newestModTime(dir string) time.Time {
	var newest time.Time
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	return newest
}

// List returns every plugin, sorted by ID.
func (h *Host) List() []Plugin {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]Plugin, 0, len(h.order))
	for _, id := range h.order {
		e := h.plugins[id]
		p := Plugin{
			ID: e.man.ID, Name: e.man.Name, Version: e.man.Version,
			Description: e.man.Description, Author: e.man.Author,
			Permissions:  append([]string(nil), e.man.Permissions...),
			Enabled:      e.enabled && len(e.needsConsent) == 0,
			Loaded:       e.loaded,
			Error:        e.errMsg,
			NeedsConsent: append([]string(nil), e.needsConsent...),
			Tools:        len(e.man.Contributes.Tools), Commands: len(e.man.Contributes.Commands),
			Panels: len(e.man.Contributes.Slots), Dir: e.man.Dir,
		}
		for key := range e.man.Contributes.Settings {
			p.SettingsKeys = append(p.SettingsKeys, key)
		}
		sort.Strings(p.SettingsKeys)
		out = append(out, p)
	}
	return out
}

// Plugin returns one plugin.
func (h *Host) Plugin(id string) (Plugin, bool) {
	for _, p := range h.List() {
		if p.ID == id {
			return p, true
		}
	}
	return Plugin{}, false
}

// Diagnostics returns the rejected packages.
func (h *Host) Diagnostics() []Diagnostic {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return append([]Diagnostic(nil), h.diags...)
}

// SetEnabled turns a plugin on or off. Disabling deactivates it and removes its
// tools; enabling registers them again.
func (h *Host) SetEnabled(id string, enabled bool) error {
	h.mu.Lock()
	e, ok := h.plugins[id]
	if !ok {
		h.mu.Unlock()
		return fmt.Errorf("plugin %s is not installed", id)
	}
	if enabled && len(e.needsConsent) > 0 {
		h.mu.Unlock()
		return fmt.Errorf("plugin %s needs permission consent first", id)
	}
	e.enabled = enabled
	e.errMsg = ""
	h.mu.Unlock()
	if err := h.kv.setEnabled(id, enabled); err != nil {
		return err
	}
	if !enabled {
		h.deactivate(id)
	}
	h.refreshContributions()
	return nil
}

// Approve grants the current manifest's permissions and enables the plugin.
func (h *Host) Approve(ctx context.Context, id string) error {
	h.mu.RLock()
	e, ok := h.plugins[id]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("plugin %s is not installed", id)
	}
	if h.deps.Grants == nil {
		return errors.New("plugin host: no grant store")
	}
	if err := h.deps.Grants.Approve(ctx, id, e.man.Version, e.man.Permissions); err != nil {
		return err
	}
	h.mu.Lock()
	e.needsConsent = nil
	e.enabled = true
	h.mu.Unlock()
	if err := h.kv.setEnabled(id, true); err != nil {
		return err
	}
	h.refreshContributions()
	return nil
}

// Uninstall removes a package, its storage and its consent.
func (h *Host) Uninstall(ctx context.Context, id string) error {
	h.mu.Lock()
	e, ok := h.plugins[id]
	if !ok {
		h.mu.Unlock()
		return fmt.Errorf("plugin %s is not installed", id)
	}
	delete(h.plugins, id)
	for i, existing := range h.order {
		if existing == id {
			h.order = append(h.order[:i], h.order[i+1:]...)
			break
		}
	}
	h.mu.Unlock()
	h.deactivate(id)
	if err := os.RemoveAll(e.man.Dir); err != nil {
		return err
	}
	if err := h.kv.remove(id); err != nil {
		return err
	}
	if h.deps.Grants != nil {
		if err := h.deps.Grants.Revoke(ctx, id); err != nil {
			return err
		}
	}
	h.refreshContributions()
	return nil
}

// Reload re-reads one package from disk. A changed manifest replaces the old
// one; a changed wasm module is recompiled on the next activation.
func (h *Host) Reload(id string) error {
	h.mu.RLock()
	e, ok := h.plugins[id]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("plugin %s is not installed", id)
	}
	h.deactivate(id)
	man, err := manifest.Load(e.man.Dir, manifest.Options{
		SupportedAPI: sdk.Version, AppVersion: h.opts.AppVersion,
		PublicSlots: sdk.PublicSlots, ValidateWhen: h.opts.ValidateWhen,
	})
	if err != nil {
		h.mu.Lock()
		e.errMsg = err.Error()
		e.enabled = false
		h.mu.Unlock()
		h.refreshContributions()
		return err
	}
	pending, err := h.pendingConsent(man)
	if err != nil {
		return err
	}
	h.mu.Lock()
	e.man = man
	e.needsConsent = pending
	e.errMsg = ""
	e.mtime = newestModTime(man.Dir)
	e.hooks = manifestHooks(man)
	h.mu.Unlock()
	h.refreshContributions()
	return nil
}

// ReloadAll reloads every package.
func (h *Host) ReloadAll() {
	h.mu.RLock()
	ids := append([]string(nil), h.order...)
	h.mu.RUnlock()
	for _, id := range ids {
		_ = h.Reload(id)
	}
}

// pendingConsent diffs a manifest's permissions against the stored grant.
func (h *Host) pendingConsent(man *manifest.Plugin) ([]string, error) {
	if h.deps.Grants == nil {
		return append([]string(nil), man.Permissions...), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return h.deps.Grants.Pending(ctx, man.ID, man.Version, man.Permissions)
}

// deactivate stops the worker and forgets the instance. It is asynchronous on
// purpose: the caller may be the UI thread (which must never wait for a plugin
// call) or the worker itself when a crash disables the plugin, and a worker
// cannot wait for its own shutdown.
func (h *Host) deactivate(id string) {
	h.mu.Lock()
	e, ok := h.plugins[id]
	var w *worker
	if ok {
		w = e.worker
		e.worker = nil
		e.loaded = false
	}
	h.mu.Unlock()
	if w != nil {
		go w.close()
	}
}

// watch polls package modification times and reloads changed plugins.
func (h *Host) watch(ctx context.Context) {
	defer close(h.watchDone)
	ticker := time.NewTicker(h.opts.WatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		type change struct {
			id  string
			dir string
		}
		var changes []change
		h.mu.RLock()
		for _, id := range h.order {
			e := h.plugins[id]
			if !e.enabled || e.man.Dir == "" {
				continue
			}
			if mt := newestModTime(e.man.Dir); mt.After(e.mtime) {
				changes = append(changes, change{id: id, dir: e.man.Dir})
			}
		}
		h.mu.RUnlock()
		for _, c := range changes {
			h.opts.Logger.Info("plugin changed on disk, reloading", "plugin", c.id)
			if err := h.Reload(c.id); err != nil {
				h.opts.Logger.Warn("plugin reload failed", "plugin", c.id, "err", err)
			}
		}
	}
}

// lookup returns an entry's manifest and enabled state.
func (h *Host) lookup(id string) (*entry, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	e, ok := h.plugins[id]
	return e, ok
}

// kvStore wraps the plugin storage rows.
type kvStore struct{ db *db.DB }

// enabled reads the persisted enabled flag; a missing row means enabled, which
// is what a freshly copied plugin should be.
func (s *kvStore) enabled(id string) (bool, error) {
	var enabled int
	err := s.db.Read().QueryRow(`SELECT enabled FROM plugin_state WHERE plugin_id = ?`, id).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, db.Classify(err)
	}
	return enabled != 0, nil
}

// setEnabled persists the flag.
func (s *kvStore) setEnabled(id string, enabled bool) error {
	value := 0
	if enabled {
		value = 1
	}
	_, err := s.db.Write().Exec(`
		INSERT INTO plugin_state (plugin_id, enabled, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(plugin_id) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at`,
		id, value, time.Now().Unix())
	return db.Classify(err)
}

// remove deletes a plugin's state and its whole key-value store.
func (s *kvStore) remove(id string) error {
	return s.db.Tx(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM plugin_kv WHERE plugin_id = ?`, id); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM plugin_state WHERE plugin_id = ?`, id)
		return err
	})
}

// get reads one key of a plugin's store.
func (s *kvStore) get(ctx context.Context, pluginID, key string) (string, bool, error) {
	if err := checkKVKey(key); err != nil {
		return "", false, err
	}
	var value string
	err := s.db.Read().QueryRowContext(ctx,
		`SELECT value FROM plugin_kv WHERE plugin_id = ? AND key = ?`, pluginID, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, db.Classify(err)
	}
	return value, true, nil
}

// set writes one key.
func (s *kvStore) set(ctx context.Context, pluginID, key, value string) error {
	if err := checkKVKey(key); err != nil {
		return err
	}
	_, err := s.db.Write().ExecContext(ctx, `
		INSERT INTO plugin_kv (plugin_id, key, value, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(plugin_id, key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		pluginID, key, value, time.Now().Unix())
	return db.Classify(err)
}

// del removes one key.
func (s *kvStore) del(ctx context.Context, pluginID, key string) error {
	if err := checkKVKey(key); err != nil {
		return err
	}
	_, err := s.db.Write().ExecContext(ctx,
		`DELETE FROM plugin_kv WHERE plugin_id = ? AND key = ?`, pluginID, key)
	return db.Classify(err)
}

// list returns the keys with a prefix.
func (s *kvStore) list(ctx context.Context, pluginID, prefix string) ([]string, error) {
	rows, err := s.db.Read().QueryContext(ctx,
		`SELECT key FROM plugin_kv WHERE plugin_id = ? AND key LIKE ? ORDER BY key`,
		pluginID, escapeLike(prefix)+"%")
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, db.Classify(err)
		}
		out = append(out, key)
	}
	return out, rows.Err()
}

// checkKVKey bounds the keyspace a plugin can create.
func checkKVKey(key string) error {
	if strings.TrimSpace(key) == "" {
		return errors.New("kv: empty key")
	}
	if len(key) > 256 {
		return errors.New("kv: key is longer than 256 bytes")
	}
	return nil
}

// escapeLike makes a prefix literal in a LIKE pattern.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
