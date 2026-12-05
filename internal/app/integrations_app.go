package app

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"poietica/internal/features/integrations"
	integrationsview "poietica/internal/features/integrations/view"
	"poietica/internal/kit/errs"
	"poietica/internal/plugins"
	"poietica/internal/ui/theme"
)

// legacyPluginSource adapts the goja manager to the integrations feature's
// headless plugin port. P5 replaces this adapter with the WASM host.
type legacyPluginSource struct{ a *App }

// List implements integrations.PluginSource.
func (l legacyPluginSource) List() []integrations.Plugin {
	out := make([]integrations.Plugin, 0, len(plugins.OfficialPlugins())+4)
	for _, official := range plugins.OfficialPlugins() {
		out = append(out, integrations.Plugin{
			ID: official.ID, Name: official.Name, Version: official.Version,
			Description: official.Description, Official: true, Enabled: true, Loaded: true,
			Settings: official.Settings,
		})
	}
	if l.a.plugins == nil {
		return out
	}
	for _, info := range l.a.plugins.List() {
		out = append(out, integrations.Plugin{
			ID: info.ID, Name: info.Name, Version: info.Version, Description: info.Description,
			Author: info.Author, Permissions: info.Permissions, Enabled: info.Enabled,
			Loaded: info.Loaded, Tools: info.Tools, Commands: info.Commands, Panels: info.Panels,
			Dir: info.Dir, Error: info.Error,
		})
	}
	return out
}

// Dir implements integrations.PluginSource.
func (l legacyPluginSource) Dir() string { return l.a.paths.Plugins }

// SetEnabled implements integrations.PluginSource.
func (l legacyPluginSource) SetEnabled(id string, enabled bool) error {
	if l.a.plugins == nil {
		return errs.Newf(errs.ErrUnsupported, "plugin host is not available")
	}
	return l.a.plugins.SetEnabled(id, enabled)
}

// Reload implements integrations.PluginSource.
func (l legacyPluginSource) Reload(id string) error {
	if l.a.plugins == nil {
		return errs.Newf(errs.ErrUnsupported, "plugin host is not available")
	}
	return l.a.plugins.Reload(id)
}

// ReloadAll implements integrations.PluginSource.
func (l legacyPluginSource) ReloadAll() {
	if l.a.plugins != nil {
		l.a.plugins.ReloadAll()
	}
}

// legacyMCPConfig reads the old mcp.servers setting for the one-time import.
type legacyMCPConfig struct{ a *App }

// LegacyMCPServers implements integrations.LegacyMCP.
func (l legacyMCPConfig) LegacyMCPServers() []integrations.MCPServer {
	raw, ok := l.a.store.GetSetting("mcp.servers")
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var cfgs []struct {
		Name    string            `json:"name"`
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
		Enabled bool              `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(raw), &cfgs); err != nil {
		return nil
	}
	out := make([]integrations.MCPServer, 0, len(cfgs))
	for _, cfg := range cfgs {
		if strings.TrimSpace(cfg.Name) == "" || strings.TrimSpace(cfg.Command) == "" {
			continue
		}
		out = append(out, integrations.MCPServer{
			Name: cfg.Name, Command: cfg.Command, Args: cfg.Args, Env: cfg.Env,
			Enabled: cfg.Enabled || cfg.Command != "",
		})
	}
	return out
}

// legacyMCPStatus reads the legacy engine's live MCP connection state.
type legacyMCPStatus struct{ a *App }

// Status implements integrations.MCPStatusSource.
func (l legacyMCPStatus) Status() map[string]integrations.MCPStatus {
	out := map[string]integrations.MCPStatus{}
	if l.a.engine == nil {
		return out
	}
	mgr := l.a.engine.MCP()
	if mgr == nil {
		return out
	}
	for _, status := range mgr.Status() {
		out[status.Name] = integrations.MCPStatus{
			Connected: status.Connected, Tools: status.Tools, Error: status.Error,
			UpdatedAt: status.UpdatedAt,
		}
	}
	return out
}

// mcpServersChanged mirrors the new server table to the legacy engine while
// both run. The new agent runtime gets MCP through plugin/mcp in P5.
func (a *App) mcpServersChanged(servers []integrations.MCPServer) {
	cfgs := make([]map[string]any, 0, len(servers))
	for _, server := range servers {
		if !server.Enabled {
			continue
		}
		cfgs = append(cfgs, map[string]any{
			"name": server.Name, "command": server.Command, "args": server.Args,
			"env": server.Env, "enabled": true,
		})
	}
	data, err := json.Marshal(cfgs)
	if err != nil {
		return
	}
	_ = a.store.SetSetting("mcp.servers", string(data))
	if a.engine != nil {
		go func() {
			_ = a.engine.ConnectMCP(context.Background())
		}()
	}
}

// integrationsNewPage renders one integrations settings page.
func (a *App) integrationsNewPage(c *ui.Context, section string) {
	if !a.renderIntegrationsPage(c, section) {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "集成模块不可用").FontSize(14)
		})
	}
}

// renderIntegrationsPage draws a page and reports whether this module owns it.
func (a *App) renderIntegrationsPage(c *ui.Context, section string) bool {
	if a.integrations == nil || !integrationsview.Handles(section) {
		return false
	}
	a.ensureIntegrations(section)
	m := &a.intView
	m.OnPluginToggle = a.togglePlugin
	m.OnPluginReload = a.reloadPlugin
	m.OnPluginReloadAll = a.reloadAllPlugins
	m.OnPluginOpenDir = a.OpenPluginsFolder
	m.OnPluginSettings = func(route string) { a.router.Push(route) }
	m.OnSkillToggle = a.toggleSkill
	m.OnMCPNew = a.openMCPForm
	m.OnMCPEdit = a.editMCPForm
	m.OnMCPToggle = a.toggleMCP
	m.OnMCPDelete = a.deleteMCP
	m.OnMCPSave = a.saveMCP
	m.OnMCPCancel = func() { m.MCPFormOpen = false }
	m.OnRefresh = func() { a.refreshIntegrations(section) }
	m.OnDismiss = func() { m.Message, m.Error = "", "" }
	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs(c))
		theme.Enter(res)
		defer theme.Exit()
	}
	switch section {
	case "plugins":
		m.PluginsPage(c)
	case "skills":
		m.SkillsPage(c)
	case "mcp":
		m.MCPPage(c)
	case "subagents":
		m.AgentsPage(c)
	}
	return true
}

// ensureIntegrations loads a section once.
func (a *App) ensureIntegrations(section string) {
	if a.integrations == nil || a.intLoaded[section] || a.intLoading[section] {
		return
	}
	a.reloadIntegrations(section)
}

// refreshIntegrations reloads a section even after it was loaded.
func (a *App) refreshIntegrations(section string) {
	if a.intLoading[section] {
		return
	}
	a.intLoaded[section] = false
	a.reloadIntegrations(section)
}

// reloadIntegrations reads one section off the UI thread and applies it on
// the next frame.
func (a *App) reloadIntegrations(section string) {
	if a.integrations == nil || a.intLoading[section] {
		return
	}
	a.intLoading[section] = true
	a.intView.Loading = true
	workspace := a.defaultWorkspace()
	go func() {
		apply, err := a.loadIntegrations(section, workspace)
		a.uiPost(func() {
			a.intLoading[section] = false
			a.intView.Loading = false
			a.intLoaded[section] = true
			if err != nil {
				a.intView.Error = err.Error()
			} else {
				apply()
			}
			a.invalidate()
		})
	}()
}

// loadIntegrations reads a section and returns the UI-thread assignment.
func (a *App) loadIntegrations(section, workspace string) (func(), error) {
	switch section {
	case "plugins":
		plugins := convertPlugins(a.integrations.Plugins())
		return func() { a.intView.Plugins = plugins }, nil
	case "skills":
		skills, err := a.integrations.ListSkills(context.Background(), workspace)
		if err != nil {
			return nil, err
		}
		out := convertSkills(skills)
		return func() { a.intView.Skills = out }, nil
	case "mcp":
		servers, err := a.integrations.ListMCPServers(context.Background())
		if err != nil {
			return nil, err
		}
		out := convertServers(servers, a.integrations.MCPStatuses())
		return func() { a.intView.Servers = out }, nil
	case "subagents":
		agents := convertAgents(a.integrations.ListAgents(workspace))
		return func() { a.intView.Agents = agents }, nil
	}
	return func() {}, nil
}

func (a *App) togglePlugin(id string, enabled bool) {
	go func() {
		err := a.integrations.SetPluginEnabled(id, enabled)
		a.uiPost(func() {
			if err != nil {
				a.intView.Error = err.Error()
			} else {
				a.intView.Message = "插件已更新。"
				a.refreshIntegrations("plugins")
			}
			a.invalidate()
		})
	}()
}

func (a *App) reloadPlugin(id string) {
	go func() {
		err := a.integrations.ReloadPlugin(id)
		a.uiPost(func() {
			if err != nil {
				a.intView.Error = err.Error()
			} else {
				a.intView.Message = "插件已重载。"
				a.refreshIntegrations("plugins")
			}
			a.invalidate()
		})
	}()
}

func (a *App) reloadAllPlugins() {
	go func() {
		a.integrations.ReloadAllPlugins()
		a.uiPost(func() {
			a.intView.Message = "已重载全部插件。"
			a.refreshIntegrations("plugins")
			a.invalidate()
		})
	}()
}

func (a *App) toggleSkill(path string, enabled bool) {
	go func() {
		err := a.integrations.SetSkillEnabled(context.Background(), path, enabled)
		a.uiPost(func() {
			if err != nil {
				a.intView.Error = err.Error()
			} else {
				a.refreshIntegrations("skills")
			}
			a.invalidate()
		})
	}()
}

func (a *App) openMCPForm() {
	a.intView.MCPFormOpen = true
	a.intView.MCPForm = integrationsview.MCPForm{Enabled: true}
	a.intView.Message, a.intView.Error = "", ""
}

func (a *App) editMCPForm(id string) {
	for _, server := range a.intView.Servers {
		if server.ID != id {
			continue
		}
		a.intView.MCPFormOpen = true
		a.intView.MCPForm = integrationsview.MCPForm{
			ID: server.ID, Name: server.Name, Command: server.Command,
			Args: strings.Join(server.Args, "\n"), Env: envLines(server.Env),
			Enabled: server.Enabled,
		}
		a.intView.Message, a.intView.Error = "", ""
		return
	}
}

func (a *App) toggleMCP(id string, enabled bool) {
	go func() {
		err := a.integrations.SetMCPEnabled(context.Background(), id, enabled)
		a.uiPost(func() {
			if err != nil {
				a.intView.Error = err.Error()
			} else {
				a.refreshIntegrations("mcp")
			}
			a.invalidate()
		})
	}()
}

func (a *App) deleteMCP(id string) {
	go func() {
		err := a.integrations.DeleteMCPServer(context.Background(), id)
		a.uiPost(func() {
			if err != nil {
				a.intView.Error = err.Error()
			} else {
				a.intView.Message = "服务器已删除。"
				a.refreshIntegrations("mcp")
			}
			a.invalidate()
		})
	}()
}

func (a *App) saveMCP(form integrationsview.MCPForm) {
	env, err := parseEnv(form.Env)
	if err != nil {
		a.intView.Error = err.Error()
		return
	}
	server := integrations.MCPServer{
		ID: form.ID, Name: strings.TrimSpace(form.Name), Command: strings.TrimSpace(form.Command),
		Args: splitLines(form.Args), Env: env, Enabled: form.Enabled,
	}
	go func() {
		_, err := a.integrations.SaveMCPServer(context.Background(), server)
		a.uiPost(func() {
			if err != nil {
				a.intView.Error = err.Error()
				a.invalidate()
				return
			}
			a.intView.MCPFormOpen = false
			a.intView.Message = "服务器已保存。"
			a.intView.Error = ""
			a.refreshIntegrations("mcp")
			a.invalidate()
		})
	}()
}

func convertPlugins(list []integrations.Plugin) []integrationsview.Plugin {
	out := make([]integrationsview.Plugin, 0, len(list))
	for _, plugin := range list {
		out = append(out, integrationsview.Plugin{
			ID: plugin.ID, Name: plugin.Name, Version: plugin.Version, Description: plugin.Description,
			Author: plugin.Author, Permissions: plugin.Permissions, Enabled: plugin.Enabled,
			Loaded: plugin.Loaded, Official: plugin.Official, Tools: plugin.Tools,
			Commands: plugin.Commands, Panels: plugin.Panels, Dir: plugin.Dir,
			Error: plugin.Error, Settings: plugin.Settings,
		})
	}
	return out
}

func convertSkills(list []integrations.Skill) []integrationsview.Skill {
	out := make([]integrationsview.Skill, 0, len(list))
	for _, skill := range list {
		out = append(out, integrationsview.Skill{
			Name: skill.Name, Description: skill.Description, Path: skill.Path,
			Source: skill.Source, Tools: skill.Tools, Enabled: skill.Enabled, Content: skill.Content,
		})
	}
	return out
}

func convertAgents(list []integrations.AgentDefinition) []integrationsview.Agent {
	out := make([]integrationsview.Agent, 0, len(list))
	for _, agent := range list {
		out = append(out, integrationsview.Agent{
			Name: agent.Name, Description: agent.Description, SystemPrompt: agent.SystemPrompt,
			Source: agent.Source, Path: agent.Path, Model: agent.Model, Mode: agent.Mode,
			Tools: agent.Tools, Disallowed: agent.Disallowed, MaxSteps: agent.MaxSteps,
			ReadOnly: agent.ReadOnly, Background: agent.Background,
		})
	}
	return out
}

func convertServers(list []integrations.MCPServer, statuses map[string]integrations.MCPStatus) []integrationsview.MCPServer {
	out := make([]integrationsview.MCPServer, 0, len(list))
	for _, server := range list {
		status := statuses[server.Name]
		out = append(out, integrationsview.MCPServer{
			ID: server.ID, Name: server.Name, Command: server.Command, Args: server.Args,
			Env: server.Env, Enabled: server.Enabled, Connected: status.Connected,
			Tools: status.Tools, StatusError: status.Error, UpdatedAt: status.UpdatedAt,
		})
	}
	return out
}

func splitLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func parseEnv(text string) (map[string]string, error) {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, errs.Newf(errs.ErrInvalid, "环境变量应按 KEY=VALUE 每行一个")
		}
		out[key] = strings.TrimSpace(value)
	}
	return out, nil
}

func envLines(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+env[key])
	}
	return strings.Join(lines, "\n")
}
