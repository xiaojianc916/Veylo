// Package plugins implements Poietica's runtime plugin system: JavaScript
// plugins loaded from disk without recompiling the app, with permissions,
// agent tools, commands, events and declarative native panels.
package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"poietica/internal/domain"
	"poietica/internal/store"
	"poietica/internal/tools"
)

// Bridge is what the host API may do to the running app.
type Bridge interface {
	ListThreads() []domain.Thread
	GetThread(id string) (domain.Thread, []domain.Message, error)
	CreateThread(title string) (domain.Thread, error)
	SendMessage(threadID, text string) error
	Notify(title, body string)
	Invalidate()
	Log(pluginID, message string)
}

// Info is a plugin's public listing.
type Info struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Permissions []string `json:"permissions"`
	Enabled     bool     `json:"enabled"`
	Loaded      bool     `json:"loaded"`
	Error       string   `json:"error,omitempty"`
	Commands    int      `json:"commands"`
	Panels      int      `json:"panels"`
	Tools       int      `json:"tools"`
	Dir         string   `json:"dir"`
}

// PanelRef names one contributed panel.
type PanelRef struct {
	PluginID    string
	PluginName  string
	ID          string
	Title       string
	Description string
}

// CommandRef names one contributed command.
type CommandRef struct {
	PluginID   string
	PluginName string
	ID         string
	Title      string
}

type commandDef struct {
	ID    string
	Title string
	Fn    goja.Callable
}

type panelDef struct {
	ID          string
	Title       string
	Description string
	Render      goja.Callable
}

type toolDef struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Safety      domain.Safety
	Fn          goja.Callable
}

// Instance is one loaded (or disabled/broken) plugin.
type Instance struct {
	Manifest
	Dir      string
	Enabled  bool
	Loaded   bool
	LoadErr  string
	mu       sync.Mutex
	vm       *goja.Runtime
	commands map[string]commandDef
	panels   map[string]panelDef
	actions  map[string]goja.Callable
	tools    map[string]toolDef
	events   map[string][]goja.Callable
}

// Manager discovers, loads and serves plugins.
type Manager struct {
	dir      string
	store    *store.Store
	registry *tools.Registry
	bridge   Bridge

	loadMu sync.Mutex

	mu        sync.RWMutex
	instances map[string]*Instance
	sigs      map[string]string
}

// New returns a manager rooted at dir.
func New(dir string, st *store.Store, registry *tools.Registry, bridge Bridge) *Manager {
	_ = os.MkdirAll(dir, 0o755)
	return &Manager{
		dir:       dir,
		store:     st,
		registry:  registry,
		bridge:    bridge,
		instances: map[string]*Instance{},
		sigs:      map[string]string{},
	}
}

// Dir returns the plugins directory.
func (m *Manager) Dir() string { return m.dir }

// LoadAll scans the plugin directory and loads every plugin.
func (m *Manager) LoadAll() {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()
	m.scanLocked()
	m.bridge.Invalidate()
}

// ReloadAll rescans and reloads every enabled plugin.
func (m *Manager) ReloadAll() {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()
	// Drop every registration so removed tools disappear.
	m.mu.RLock()
	ids := make([]string, 0, len(m.instances))
	for id := range m.instances {
		ids = append(ids, id)
	}
	m.mu.RUnlock()
	for _, id := range ids {
		m.registry.RemoveSource(id)
	}
	m.mu.Lock()
	m.instances = map[string]*Instance{}
	m.mu.Unlock()
	m.scanLocked()
	m.bridge.Invalidate()
}

func (m *Manager) scanLocked() {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		m.bridge.Log("plugins", "read plugins directory: "+err.Error())
		return
	}
	records, _ := m.store.ListPluginRecords()
	seen := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(m.dir, e.Name())
		manifest, err := loadManifest(dir)
		id := e.Name()
		if err == nil {
			id = manifest.ID
		}
		seen[id] = true
		enabled := true
		if rec, ok := records[id]; ok {
			enabled = rec.Enabled
		}
		if !enabled {
			if manifest.ID == "" {
				manifest = Manifest{ID: id, Name: id, Version: "-", Description: "Disabled plugin"}
			}
			m.publish(&Instance{Manifest: manifest, Dir: dir, Enabled: false})
			m.sigs[id] = signature(dir, manifest)
			continue
		}
		if err != nil {
			m.publish(&Instance{
				Manifest: Manifest{ID: id, Name: id, Version: "-", Description: "Invalid plugin"},
				Dir:      dir,
				Enabled:  true,
				LoadErr:  err.Error(),
			})
			continue
		}
		in := m.loadInstance(dir, manifest)
		m.publish(in)
		m.sigs[id] = signature(dir, manifest)
	}
	// Remove plugins whose directories disappeared.
	m.mu.Lock()
	for id := range m.instances {
		if !seen[id] {
			delete(m.instances, id)
			delete(m.sigs, id)
			m.registry.RemoveSource(id)
		}
	}
	m.mu.Unlock()
}

func (m *Manager) publish(in *Instance) {
	m.mu.Lock()
	old := m.instances[in.ID]
	m.instances[in.ID] = in
	m.mu.Unlock()
	if old != nil {
		m.registry.RemoveSource(in.ID)
	}
	if in.Loaded {
		m.registerTools(in)
	}
	if old != nil && in.LoadErr != "" {
		m.bridge.Log(in.ID, "reload failed: "+in.LoadErr)
	}
}

// Reload reloads one plugin.
func (m *Manager) Reload(id string) error {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()
	inst := m.get(id)
	if inst == nil {
		return fmt.Errorf("plugin %q is not installed", id)
	}
	dir := inst.Dir
	manifest, err := loadManifest(dir)
	if err != nil {
		m.publish(&Instance{
			Manifest: Manifest{ID: id, Name: id, Version: "-", Description: "Invalid plugin"},
			Dir:      dir,
			Enabled:  inst.Enabled,
			LoadErr:  err.Error(),
		})
		m.bridge.Invalidate()
		return err
	}
	rec, _ := m.store.ListPluginRecords()
	enabled := true
	if r, exists := rec[id]; exists {
		enabled = r.Enabled
	}
	if !enabled {
		m.publish(&Instance{Manifest: manifest, Dir: dir, Enabled: false})
		m.sigs[id] = signature(dir, manifest)
		m.bridge.Invalidate()
		return nil
	}
	in := m.loadInstance(dir, manifest)
	m.publish(in)
	m.sigs[id] = signature(dir, manifest)
	m.bridge.Invalidate()
	if in.LoadErr != "" {
		return errors.New(in.LoadErr)
	}
	return nil
}

// SetEnabled enables or disables a plugin and persists the choice.
func (m *Manager) SetEnabled(id string, enabled bool) error {
	if err := m.store.SetPluginEnabled(id, enabled); err != nil {
		return err
	}
	m.loadMu.Lock()
	defer m.loadMu.Unlock()
	inst := m.get(id)
	if inst == nil {
		return fmt.Errorf("plugin %q is not installed", id)
	}
	if !enabled {
		m.registry.RemoveSource(id)
		inst.mu.Lock()
		inst.Enabled = false
		inst.Loaded = false
		inst.LoadErr = ""
		inst.vm = nil
		inst.mu.Unlock()
		m.bridge.Invalidate()
		return nil
	}
	manifest, err := loadManifest(inst.Dir)
	if err != nil {
		m.publish(&Instance{Manifest: inst.Manifest, Dir: inst.Dir, Enabled: true, LoadErr: err.Error()})
		m.bridge.Invalidate()
		return err
	}
	in := m.loadInstance(inst.Dir, manifest)
	m.publish(in)
	m.bridge.Invalidate()
	if in.LoadErr != "" {
		return errors.New(in.LoadErr)
	}
	return nil
}

func (m *Manager) loadInstance(dir string, manifest Manifest) *Instance {
	in := &Instance{
		Manifest: manifest,
		Dir:      dir,
		Enabled:  true,
		vm:       goja.New(),
		commands: map[string]commandDef{},
		panels:   map[string]panelDef{},
		actions:  map[string]goja.Callable{},
		tools:    map[string]toolDef{},
		events:   map[string][]goja.Callable{},
	}
	m.installHost(in)
	entry := filepath.Join(dir, manifest.Entry)
	code, err := os.ReadFile(entry)
	if err != nil {
		in.LoadErr = err.Error()
		return in
	}
	if _, err := in.runScript(manifest.Entry, string(code), 4*time.Second); err != nil {
		in.LoadErr = err.Error()
		return in
	}
	in.Loaded = true
	return in
}

func (m *Manager) registerTools(in *Instance) {
	for _, d := range in.tools {
		d := d
		m.registry.Add(tools.Tool{
			Name:        d.Name,
			Description: d.Description,
			Parameters:  d.Parameters,
			Safety:      d.Safety,
			ReadOnly:    d.Safety == domain.SafetyRead,
			SideEffect:  pluginSideEffect(d.Safety),
			Permission:  pluginPermission(d.Safety),
			Risk:        pluginRisk(d.Safety),
			Source:      in.ID,
			Run: func(ctx context.Context, raw json.RawMessage, env tools.Env) (string, error) {
				var args map[string]any
				if len(raw) > 0 {
					if err := json.Unmarshal(raw, &args); err != nil {
						return "", fmt.Errorf("arguments: %w", err)
					}
				}
				v, err := in.call(d.Fn, 15*time.Second, args)
				if err != nil {
					return "", err
				}
				return valueString(v), nil
			},
		})
	}
}

// List returns every installed plugin.
func (m *Manager) List() []Info {
	m.mu.RLock()
	instances := make([]*Instance, 0, len(m.instances))
	for _, in := range m.instances {
		instances = append(instances, in)
	}
	m.mu.RUnlock()
	out := make([]Info, 0, len(instances))
	for _, in := range instances {
		out = append(out, Info{
			ID:          in.ID,
			Name:        in.Name,
			Version:     in.Version,
			Description: in.Description,
			Author:      in.Author,
			Permissions: append([]string(nil), in.Permissions...),
			Enabled:     in.Enabled,
			Loaded:      in.Loaded,
			Error:       in.LoadErr,
			Commands:    len(in.commands),
			Panels:      len(in.panels),
			Tools:       len(in.tools),
			Dir:         in.Dir,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Panels returns every panel of loaded, enabled plugins.
func (m *Manager) Panels() []PanelRef {
	m.mu.RLock()
	instances := make([]*Instance, 0, len(m.instances))
	for _, in := range m.instances {
		if in.Enabled && in.Loaded {
			instances = append(instances, in)
		}
	}
	m.mu.RUnlock()
	var out []PanelRef
	for _, in := range instances {
		in.mu.Lock()
		for _, p := range in.panels {
			out = append(out, PanelRef{PluginID: in.ID, PluginName: in.Name, ID: p.ID, Title: p.Title, Description: p.Description})
		}
		in.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PluginName != out[j].PluginName {
			return out[i].PluginName < out[j].PluginName
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// Commands returns every command of loaded, enabled plugins.
func (m *Manager) Commands() []CommandRef {
	m.mu.RLock()
	instances := make([]*Instance, 0, len(m.instances))
	for _, in := range m.instances {
		if in.Enabled && in.Loaded {
			instances = append(instances, in)
		}
	}
	m.mu.RUnlock()
	var out []CommandRef
	for _, in := range instances {
		in.mu.Lock()
		for _, c := range in.commands {
			out = append(out, CommandRef{PluginID: in.ID, PluginName: in.Name, ID: c.ID, Title: c.Title})
		}
		in.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PluginName != out[j].PluginName {
			return out[i].PluginName < out[j].PluginName
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// RunCommand runs a plugin command and returns its string result.
func (m *Manager) RunCommand(pluginID, commandID string) (string, error) {
	in := m.get(pluginID)
	if in == nil || !in.Loaded {
		return "", fmt.Errorf("plugin %q is not loaded", pluginID)
	}
	in.mu.Lock()
	cmd, ok := in.commands[commandID]
	in.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("command %q is not registered", commandID)
	}
	v, err := in.call(cmd.Fn, 10*time.Second)
	if err != nil {
		return "", err
	}
	return valueString(v), nil
}

// RenderPanel evaluates a panel render function.
func (m *Manager) RenderPanel(pluginID, panelID string, inputs map[string]string) (Node, error) {
	in := m.get(pluginID)
	if in == nil || !in.Loaded {
		return Node{}, fmt.Errorf("plugin %q is not loaded", pluginID)
	}
	in.mu.Lock()
	p, ok := in.panels[panelID]
	in.mu.Unlock()
	if !ok {
		return Node{}, fmt.Errorf("panel %q is not registered", panelID)
	}
	if inputs == nil {
		inputs = map[string]string{}
	}
	v, err := in.call(p.Render, 600*time.Millisecond, inputs)
	if err != nil {
		return Node{}, err
	}
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return Node{}, errors.New("panel render returned nothing")
	}
	return decodeNode(v.Export())
}

// RunAction runs a panel action with the panel's current inputs.
func (m *Manager) RunAction(pluginID, panelID, actionID string, inputs map[string]string) error {
	in := m.get(pluginID)
	if in == nil || !in.Loaded {
		return fmt.Errorf("plugin %q is not loaded", pluginID)
	}
	in.mu.Lock()
	fn, ok := in.actions[actionID]
	in.mu.Unlock()
	if !ok {
		return fmt.Errorf("action %q is not registered", actionID)
	}
	if inputs == nil {
		inputs = map[string]string{}
	}
	_, err := in.call(fn, 10*time.Second, map[string]any{"panel": panelID, "inputs": inputs})
	if err == nil {
		m.bridge.Invalidate()
	}
	return err
}

// Emit calls plugin event hooks. Callers should run it off the UI thread when
// hooks may be slow.
func (m *Manager) Emit(event string, payload any) {
	m.mu.RLock()
	instances := make([]*Instance, 0, len(m.instances))
	for _, in := range m.instances {
		if in.Enabled && in.Loaded {
			instances = append(instances, in)
		}
	}
	m.mu.RUnlock()
	for _, in := range instances {
		in.mu.Lock()
		handlers := append([]goja.Callable(nil), in.events[event]...)
		in.mu.Unlock()
		for _, fn := range handlers {
			if _, err := in.call(fn, 2*time.Second, payload); err != nil {
				m.bridge.Log(in.ID, fmt.Sprintf("event %s: %v", event, err))
			}
		}
	}
}

// Hooks calls every event handler and collects their return values, so a
// PreToolUse hook can deny or rewrite a call.
func (m *Manager) Hooks(event string, payload any) []any {
	m.mu.RLock()
	instances := make([]*Instance, 0, len(m.instances))
	for _, in := range m.instances {
		if in.Enabled && in.Loaded {
			instances = append(instances, in)
		}
	}
	m.mu.RUnlock()
	var out []any
	for _, in := range instances {
		in.mu.Lock()
		handlers := append([]goja.Callable(nil), in.events[event]...)
		in.mu.Unlock()
		for _, fn := range handlers {
			v, err := in.call(fn, 2*time.Second, payload)
			if err != nil {
				m.bridge.Log(in.ID, fmt.Sprintf("hook %s: %v", event, err))
				continue
			}
			if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				out = append(out, v.Export())
			}
		}
	}
	return out
}

// StartWatcher polls plugin files and reloads changed plugins. It returns when
// ctx is cancelled.
func (m *Manager) StartWatcher(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.watchOnce()
		}
	}
}

func (m *Manager) watchOnce() {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return
	}
	current := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(m.dir, e.Name())
		manifest, err := loadManifest(dir)
		if err != nil {
			continue
		}
		current[manifest.ID] = true
		sig := signature(dir, manifest)
		m.mu.RLock()
		old := m.sigs[manifest.ID]
		_, exists := m.instances[manifest.ID]
		m.mu.RUnlock()
		if !exists || old != sig {
			_ = m.Reload(manifest.ID)
		}
	}
	m.mu.RLock()
	removed := []string{}
	for id := range m.instances {
		if !current[id] {
			removed = append(removed, id)
		}
	}
	m.mu.RUnlock()
	for _, id := range removed {
		m.registry.RemoveSource(id)
		m.mu.Lock()
		delete(m.instances, id)
		delete(m.sigs, id)
		m.mu.Unlock()
		m.bridge.Invalidate()
	}
}

func signature(dir string, m Manifest) string {
	var b strings.Builder
	for _, name := range []string{"plugin.json", m.Entry} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			b.WriteString("0;")
			continue
		}
		fmt.Fprintf(&b, "%d:%d;", st.ModTime().UnixNano(), st.Size())
	}
	return b.String()
}

func (m *Manager) get(id string) *Instance {
	m.mu.RLock()
	in := m.instances[id]
	m.mu.RUnlock()
	return in
}

// call runs a JS function under the instance lock with an interrupt timer.
func (in *Instance) call(fn goja.Callable, timeout time.Duration, args ...any) (goja.Value, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.vm == nil {
		return nil, errors.New("plugin is not loaded")
	}
	vals := make([]goja.Value, len(args))
	for i, a := range args {
		vals[i] = in.vm.ToValue(a)
	}
	timer := time.AfterFunc(timeout, func() {
		in.vm.Interrupt("plugin call timed out")
	})
	defer timer.Stop()
	v, err := fn(goja.Undefined(), vals...)
	in.vm.ClearInterrupt()
	if err != nil {
		if _, ok := err.(*goja.InterruptedError); ok {
			return nil, fmt.Errorf("plugin call timed out after %s", timeout)
		}
		return nil, err
	}
	return v, nil
}

func (in *Instance) runScript(name, code string, timeout time.Duration) (goja.Value, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	timer := time.AfterFunc(timeout, func() {
		in.vm.Interrupt("plugin load timed out")
	})
	defer timer.Stop()
	v, err := in.vm.RunScript(name, code)
	in.vm.ClearInterrupt()
	if err != nil {
		if _, ok := err.(*goja.InterruptedError); ok {
			return nil, fmt.Errorf("plugin load timed out after %s", timeout)
		}
		return nil, err
	}
	return v, nil
}

func valueString(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	if s, ok := v.Export().(string); ok {
		return s
	}
	raw, err := json.Marshal(v.Export())
	if err != nil {
		return fmt.Sprint(v.Export())
	}
	return string(raw)
}

func exportMap(v goja.Value) map[string]any {
	if v == nil {
		return nil
	}
	m, _ := v.Export().(map[string]any)
	return m
}

func mapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func pluginSideEffect(s domain.Safety) string {
	switch s {
	case domain.SafetyRead:
		return "none"
	case domain.SafetyShell:
		return "system"
	default:
		return "workspace"
	}
}

func pluginPermission(s domain.Safety) string {
	switch s {
	case domain.SafetyRead:
		return "read"
	case domain.SafetyShell:
		return "shell"
	default:
		return "edit"
	}
}

func pluginRisk(s domain.Safety) string {
	switch s {
	case domain.SafetyRead:
		return "low"
	case domain.SafetyShell:
		return "high"
	default:
		return "medium"
	}
}
