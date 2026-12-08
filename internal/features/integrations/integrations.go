// Package integrations owns the management surface for extensions: installed
// plugins, MCP servers, prompt skills and subagent definitions. It does not
// execute plugin code or connect MCP servers; the composition root supplies
// those ports.
package integrations

import (
	"context"
	"embed"
	"os"
	"path/filepath"
	"strings"
	"time"

	"veylo/internal/base/db"
	"veylo/internal/base/secret"
	"veylo/internal/kit/errs"
	"veylo/internal/workbench"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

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
	// NeedsConsent lists permissions this version adds that the user has not
	// approved; the plugin does not run until they are granted.
	NeedsConsent []string
}

// PluginSource is the headless plugin host.
type PluginSource interface {
	List() []Plugin
	Dir() string
	SetEnabled(id string, enabled bool) error
	Reload(id string) error
	ReloadAll()
	// Approve grants a plugin's declared permissions and enables it.
	Approve(ctx context.Context, id string) error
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
	// OnServersChanged runs after an MCP server is created, updated or
	// deleted, so the composition root can mirror the list to the runtime.
	OnServersChanged func([]MCPServer)
	// ExtraSkillRoots and ExtraAgentRoots are plugin-provided directories, in
	// addition to the user and workspace roots.
	ExtraSkillRoots []string
	ExtraAgentRoots []string
	// Secrets stores an MCP server's OAuth client secret; nil disables OAuth
	// configuration (a server may still use an unauthenticated endpoint).
	Secrets SecretStore
}

// SecretStore is the credential port an MCP server's OAuth client uses.
type SecretStore interface {
	Get(ref secret.Ref) ([]byte, error)
	Set(ref secret.Ref, value []byte) error
}

type Module struct {
	deps Deps
}

func New(deps Deps) *Module { return &Module{deps: deps} }

func (m *Module) Name() string { return "integrations" }

func (m *Module) Migrations() []db.Migration { return Migrations() }

// Contribute adds this module's interface. Extension management is a route and
// a set of settings pages, which the app registers because the pages are mostly
// hand-written; the composer's skill commands are contributed by the app's
// slash provider, which reads the module's catalog.
func (m *Module) Contribute(*workbench.Registry) {}

func (m *Module) Start(context.Context) error { return nil }

func (m *Module) Stop(context.Context) error { return nil }

// Plugins returns the installed plugins, built-ins first.
func (m *Module) Plugins() []Plugin {
	if m.deps.Plugins == nil {
		return nil
	}
	return m.deps.Plugins.List()
}

func (m *Module) PluginsDir() string {
	if m.deps.Plugins == nil {
		return ""
	}
	return m.deps.Plugins.Dir()
}

func (m *Module) SetPluginEnabled(pluginID string, enabled bool) error {
	if m.deps.Plugins == nil {
		return errs.Newf(errs.ErrUnsupported, "plugin host is not available")
	}
	return m.deps.Plugins.SetEnabled(pluginID, enabled)
}

func (m *Module) ReloadPlugin(pluginID string) error {
	if m.deps.Plugins == nil {
		return errs.Newf(errs.ErrUnsupported, "plugin host is not available")
	}
	return m.deps.Plugins.Reload(pluginID)
}

func (m *Module) ReloadAllPlugins() {
	if m.deps.Plugins != nil {
		m.deps.Plugins.ReloadAll()
	}
}

// SetExtraRoots replaces the plugin-provided skill and agent directories after
// a plugin was enabled, disabled or updated.
func (m *Module) SetExtraRoots(skills, agents []string) {
	m.deps.ExtraSkillRoots = append([]string(nil), skills...)
	m.deps.ExtraAgentRoots = append([]string(nil), agents...)
}

func (m *Module) ApprovePlugin(ctx context.Context, pluginID string) error {
	if m.deps.Plugins == nil {
		return errs.Newf(errs.ErrUnsupported, "plugin host is not available")
	}
	return m.deps.Plugins.Approve(ctx, pluginID)
}

func (m *Module) MCPStatuses() map[string]MCPStatus {
	if m.deps.MCPStatus == nil {
		return nil
	}
	return m.deps.MCPStatus.Status()
}

// workspaceRoots returns the conventional workspace skill/agent directories,
// least specific first so .veylo wins.
func workspaceRoots(workspace string) []string {
	if strings.TrimSpace(workspace) == "" {
		return nil
	}
	return []string{
		filepath.Join(workspace, ".zcode"),
		filepath.Join(workspace, ".claude"),
		filepath.Join(workspace, ".agents"),
		filepath.Join(workspace, ".veylo"),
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
