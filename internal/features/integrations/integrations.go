// Package integrations owns the management surface for extensions: installed
// plugins, MCP servers, prompt skills and subagent definitions. It discovers
// skills and agents from the user and workspace roots, stores MCP server
// configuration, and delegates plugin lifecycle to a headless PluginSource.
//
// The package does not execute plugin code or connect MCP servers itself; the
// composition root supplies those ports. That keeps the feature free of the UI
// and of the legacy goja host while P5 replaces it with the WASM host.
package integrations

import (
	"context"
	"embed"
	"os"
	"path/filepath"
	"strings"
	"time"

	"poietica/internal/base/db"
	"poietica/internal/kit/errs"
	"poietica/internal/kit/id"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migrations returns this module's tables.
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
			Module: "integrations", Version: len(out) + 1, Name: e.Name(), SQL: string(data),
		})
	}
	return out
}

// Plugin is one installed or built-in plugin as the management surface sees
// it. The data is a copy; callers never hold the host's instance.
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
	// Settings is the settings route for an official plugin.
	Settings string
}

// PluginSource is the headless plugin host. The legacy goja manager implements
// it through an app adapter; P5's WASM host will implement the same methods.
type PluginSource interface {
	List() []Plugin
	Dir() string
	SetEnabled(id string, enabled bool) error
	Reload(id string) error
	ReloadAll()
}

// MCPStatus is one server's connection state, supplied by the runtime that
// owns the connection.
type MCPStatus struct {
	Connected bool
	Tools     int
	Error     string
	UpdatedAt time.Time
}

// MCPStatusSource reports live MCP connection state by server name.
type MCPStatusSource interface {
	Status() map[string]MCPStatus
}

// LegacyMCP reads the pre-refactor server list for the one-time import. It is
// removed with the legacy engine.
type LegacyMCP interface {
	LegacyMCPServers() []MCPServer
}

// Deps are the module's collaborators.
type Deps struct {
	DB *db.DB
	// UserDir is the data directory. User skills live in <UserDir>/skills and
	// user agents in <UserDir>/agents.
	UserDir string
	// Plugins is the headless plugin host; nil means no plugin support.
	Plugins PluginSource
	// MCPStatus reports live connection state; nil means all servers are
	// shown as disconnected.
	MCPStatus MCPStatusSource
	// LegacyMCP imports the old mcp.servers setting once.
	LegacyMCP LegacyMCP
	// OnServersChanged runs after an MCP server is created, updated or
	// deleted, so the composition root can mirror the list to the runtime.
	OnServersChanged func([]MCPServer)
}

// Module owns extension management.
type Module struct {
	deps Deps
}

// New returns the module.
func New(deps Deps) *Module { return &Module{deps: deps} }

// Name implements the module contract.
func (m *Module) Name() string { return "integrations" }

// Migrations implements the module contract.
func (m *Module) Migrations() []db.Migration { return Migrations() }

// Start imports the legacy MCP server list when the new table is empty.
func (m *Module) Start(ctx context.Context) error {
	if m.deps.DB == nil || m.deps.LegacyMCP == nil {
		return nil
	}
	var count int
	if err := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM integration_mcp_servers`).Scan(&count); err != nil {
		return db.Classify(err)
	}
	if count > 0 {
		return nil
	}
	var first error
	for _, server := range m.deps.LegacyMCP.LegacyMCPServers() {
		if err := validateMCP(server); err != nil {
			continue
		}
		server.ID = string(id.New())
		now := time.Now()
		server.CreatedAt, server.UpdatedAt = now, now
		if err := m.insertMCPServer(ctx, server); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Stop implements the module contract.
func (m *Module) Stop(context.Context) error { return nil }

// Plugins returns the installed plugins, built-ins first.
func (m *Module) Plugins() []Plugin {
	if m.deps.Plugins == nil {
		return nil
	}
	return m.deps.Plugins.List()
}

// PluginsDir returns the directory plugin packages live in.
func (m *Module) PluginsDir() string {
	if m.deps.Plugins == nil {
		return ""
	}
	return m.deps.Plugins.Dir()
}

// SetPluginEnabled enables or disables a runtime plugin.
func (m *Module) SetPluginEnabled(pluginID string, enabled bool) error {
	if m.deps.Plugins == nil {
		return errs.Newf(errs.ErrUnsupported, "plugin host is not available")
	}
	return m.deps.Plugins.SetEnabled(pluginID, enabled)
}

// ReloadPlugin reloads one plugin from disk.
func (m *Module) ReloadPlugin(pluginID string) error {
	if m.deps.Plugins == nil {
		return errs.Newf(errs.ErrUnsupported, "plugin host is not available")
	}
	return m.deps.Plugins.Reload(pluginID)
}

// ReloadAllPlugins reloads every runtime plugin.
func (m *Module) ReloadAllPlugins() {
	if m.deps.Plugins != nil {
		m.deps.Plugins.ReloadAll()
	}
}

// MCPStatuses returns live connection state by server name.
func (m *Module) MCPStatuses() map[string]MCPStatus {
	if m.deps.MCPStatus == nil {
		return nil
	}
	return m.deps.MCPStatus.Status()
}

// workspaceRoots returns the conventional workspace skill/agent directories,
// least specific first so .poietica wins.
func workspaceRoots(workspace string) []string {
	if strings.TrimSpace(workspace) == "" {
		return nil
	}
	return []string{
		filepath.Join(workspace, ".zcode"),
		filepath.Join(workspace, ".claude"),
		filepath.Join(workspace, ".agents"),
		filepath.Join(workspace, ".poietica"),
	}
}

// userRoot returns <UserDir>/<name>, or "" when no data directory is known.
func (m *Module) userRoot(name string) string {
	if strings.TrimSpace(m.deps.UserDir) == "" {
		return ""
	}
	return filepath.Join(m.deps.UserDir, name)
}

// readFile reads a small text file, returning "" for a missing file.
func readFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}
