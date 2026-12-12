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

type Plugin struct {
	ID           string
	Name         string
	Version      string
	Description  string
	Author       string
	Permissions  []string
	Enabled      bool
	Loaded       bool
	Official     bool
	Tools        int
	Commands     int
	Panels       int
	Dir          string
	Error        string
	Settings     string
	NeedsConsent []string
}

type PluginSource interface {
	List() []Plugin
	Dir() string
	SetEnabled(id string, enabled bool) error
	Reload(id string) error
	ReloadAll()
	Approve(ctx context.Context, id string) error
}

type MCPStatus struct {
	Connected bool
	Tools     int
	Error     string
	UpdatedAt time.Time
}

type MCPStatusSource interface {
	Status() map[string]MCPStatus
}

type Deps struct {
	DB               *db.DB
	UserDir          string
	Plugins          PluginSource
	MCPStatus        MCPStatusSource
	OnServersChanged func([]MCPServer)
	ExtraSkillRoots  []string
	ExtraAgentRoots  []string
	Secrets          SecretStore
}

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

func (m *Module) Contribute(*workbench.Registry) {}

func (m *Module) Start(context.Context) error { return nil }

func (m *Module) Stop(context.Context) error { return nil }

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

func (m *Module) userRoot(name string) string {
	if strings.TrimSpace(m.deps.UserDir) == "" {
		return ""
	}
	return filepath.Join(m.deps.UserDir, name)
}

func readFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}
