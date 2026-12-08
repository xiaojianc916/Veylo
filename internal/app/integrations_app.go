package app

import (
	"context"
	"errors"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/features/integrations"
	integrationsview "veylo/internal/features/integrations/view"
	"veylo/internal/kit/errs"
	"veylo/internal/locales"
	"veylo/internal/ui/theme"
)

// integrationsNewPage draws a management page. It only draws: the page's
// model is prepared by prepareIntegrationsPage in tick.
func (a *App) integrationsNewPage(section string) {
	if !a.renderIntegrationsPage(section) {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(locales.WbIntegrationsUnavailable()).Style(s.FontSize(14))
		})
	}
}

// prepareIntegrationsPage fills the page's model before the frame draws it.
func (a *App) prepareIntegrationsPage(section string) {
	if a.integrations == nil || !integrationsview.Handles(section) {
		return
	}
	a.ensureIntegrations(section)
	m := &a.int.View
	m.OnPluginToggle = a.togglePlugin
	m.OnPluginApprove = a.approvePlugin
	m.OnPluginReload = a.reloadPlugin
	m.OnPluginReloadAll = a.reloadAllPlugins
	m.OnPluginOpenDir = a.OpenPluginsFolder
	m.OnPluginSettings = func(route string) { a.router.Push(route) }
	m.PluginSettingsBody = a.pluginSettingsBody
	m.OnSkillToggle = a.toggleSkill
	m.OnMCPNew = a.openMCPForm
	m.OnMCPEdit = a.editMCPForm
	m.OnMCPToggle = a.toggleMCP
	m.OnMCPDelete = a.deleteMCP
	m.OnMCPConsent = a.consentMCP
	m.OnMCPSave = a.saveMCP
	m.OnMCPCancel = func() { m.MCPFormOpen.Set(false) }
	m.OnRefresh = func() { a.refreshIntegrations(section) }
	m.OnDismiss = func() { m.Message.Set(""); m.Error.Set("") }
}

// renderIntegrationsPage draws a page and reports whether this module owns it.
func (a *App) renderIntegrationsPage(section string) bool {
	if a.integrations == nil || !integrationsview.Handles(section) {
		return false
	}
	m := &a.int.View
	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs())
		theme.PushScope(res)
		defer theme.PopScope()
	}
	switch section {
	case "plugins":
		m.PluginsPage()
	case "skills":
		m.SkillsPage()
	case "mcp":
		m.MCPPage()
	case "subagents":
		m.AgentsPage()
	}
	return true
}

func (a *App) ensureIntegrations(section string) {
	if a.integrations == nil || a.int.Loaded[section] || a.int.Loading[section] {
		return
	}
	a.reloadIntegrations(section)
}

func (a *App) refreshIntegrations(section string) {
	if a.int.Loading[section] {
		return
	}
	a.int.Loaded[section] = false
	a.reloadIntegrations(section)
}

// reloadIntegrations reads one section off the UI thread and applies it on
// the next frame.
func (a *App) reloadIntegrations(section string) {
	if a.integrations == nil || a.int.Loading[section] {
		return
	}
	a.int.Loading[section] = true
	a.int.View.Loading.Set(true)
	workspace := a.defaultWorkspace()
	go func() {
		apply, err := a.loadIntegrations(section, workspace)
		a.uiPost(func() {
			a.int.Loading[section] = false
			a.int.View.Loading.Set(false)
			a.int.Loaded[section] = true
			if err != nil {
				a.int.View.Error.Set(err.Error())
			} else {
				apply()
			}
			a.invalidate()
		})
	}()
}

func (a *App) loadIntegrations(section, workspace string) (func(), error) {
	switch section {
	case "plugins":
		plugins := convertPlugins(a.integrations.Plugins())
		return func() { a.int.View.Plugins.Set(plugins) }, nil
	case "skills":
		skills, err := a.integrations.ListSkills(context.Background(), workspace)
		if err != nil {
			return nil, err
		}
		out := convertSkills(skills)
		return func() { a.int.View.Skills.Set(out) }, nil
	case "mcp":
		// Opening the MCP page is a use: connect the lazy servers so the page
		// reports real health instead of "not connected".
		a.wakeMCP()
		servers, err := a.integrations.ListMCPServers(context.Background())
		if err != nil {
			return nil, err
		}
		out := convertServers(servers, a.integrations.MCPStatuses())
		return func() { a.int.View.Servers.Set(out) }, nil
	case "subagents":
		agents := convertAgents(a.integrations.ListAgents(workspace))
		return func() { a.int.View.Agents.Set(agents) }, nil
	}
	return func() {}, nil
}

func (a *App) togglePlugin(id string, enabled bool) {
	go func() {
		err := a.integrations.SetPluginEnabled(id, enabled)
		a.uiPost(func() {
			if err != nil {
				a.int.View.Error.Set(err.Error())
			} else {
				a.int.View.Message.Set(locales.WbPluginsUpdated())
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
				a.int.View.Error.Set(err.Error())
			} else {
				a.int.View.Message.Set(locales.WbPluginReloaded())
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
			a.int.View.Message.Set(locales.WbAllPluginsReloaded())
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
				a.int.View.Error.Set(err.Error())
			} else {
				a.refreshIntegrations("skills")
			}
			a.invalidate()
		})
	}()
}

func (a *App) openMCPForm() {
	a.int.View.MCPFormOpen.Set(true)
	a.int.View.MCPForm.SetValues(integrationsview.MCPFormValues{Enabled: true})
	a.int.View.Message.Set("")
	a.int.View.Error.Set("")
}

func (a *App) editMCPForm(id string) {
	for _, server := range a.int.View.Servers.Peek() {
		if server.ID != id {
			continue
		}
		a.int.View.MCPFormOpen.Set(true)
		a.int.View.MCPForm.SetValues(integrationsview.MCPFormValues{
			ID: server.ID, Name: server.Name, Command: server.Command,
			Args: strings.Join(server.Args, "\n"), Env: envLines(server.Env),
			Enabled: server.Enabled,
		})
		a.int.View.Message.Set("")
		a.int.View.Error.Set("")
		return
	}
}

func (a *App) consentMCP(id string) {
	go func() {
		err := a.integrations.SetMCPConsent(context.Background(), id, true)
		a.uiPost(func() {
			if err != nil {
				a.int.View.Error.Set(a.integError(err))
				a.invalidate()
				return
			}
			a.reloadIntegrations("mcp")
			a.invalidate()
		})
	}()
}

func (a *App) toggleMCP(id string, enabled bool) {
	go func() {
		err := a.integrations.SetMCPEnabled(context.Background(), id, enabled)
		a.uiPost(func() {
			if err != nil {
				a.int.View.Error.Set(err.Error())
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
				a.int.View.Error.Set(err.Error())
			} else {
				a.int.View.Message.Set(locales.WbServerDeleted())
				a.refreshIntegrations("mcp")
			}
			a.invalidate()
		})
	}()
}

func (a *App) saveMCP(form integrationsview.MCPFormValues) {
	env, err := parseEnv(form.Env)
	if err != nil {
		a.int.View.Error.Set(a.integError(err))
		return
	}
	server := integrations.MCPServer{
		ID: form.ID, Name: strings.TrimSpace(form.Name), Command: strings.TrimSpace(form.Command),
		URL: strings.TrimSpace(form.URL), Args: splitLines(form.Args), Env: env,
		OAuthTokenURL:     strings.TrimSpace(form.OAuthTokenURL),
		OAuthClientID:     strings.TrimSpace(form.OAuthClientID),
		OAuthClientSecret: strings.TrimSpace(form.OAuthClientSecret),
		OAuthScopes:       strings.Fields(form.OAuthScopes),
		Trusted:           form.Trusted, Consented: form.ID != "", Enabled: form.Enabled,
	}
	go func() {
		_, err := a.integrations.SaveMCPServer(context.Background(), server)
		a.uiPost(func() {
			if err != nil {
				a.int.View.Error.Set(a.integError(err))
				a.invalidate()
				return
			}
			a.int.View.MCPFormOpen.Set(false)
			a.int.View.Message.Set(locales.IntegServerSaved())
			a.int.View.Error.Set("")
			a.refreshIntegrations("mcp")
			a.invalidate()
		})
	}()
}

// integError maps an MCP validation code onto the user's language.
func (a *App) integError(err error) string {
	var v *integrations.ValidationError
	if !errors.As(err, &v) {
		return err.Error()
	}
	switch v.Code {
	case integrations.ErrServerName:
		return locales.IntegErrServerName()
	case integrations.ErrServerCommand:
		return locales.IntegErrServerCommand()
	case integrations.ErrEnvName:
		return locales.IntegErrEnvName(v.Arg)
	}
	return err.Error()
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
			NeedsConsent: plugin.NeedsConsent,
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
			ID: server.ID, Name: server.Name, Command: server.Command, URL: server.URL,
			Args: server.Args, Env: server.Env, Trusted: server.Trusted,
			Consented: server.Consented, OAuthTokenURL: server.OAuthTokenURL,
			OAuthClientID: server.OAuthClientID, OAuthScopes: server.OAuthScopes,
			Enabled: server.Enabled, Connected: status.Connected,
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
			return nil, errs.Newf(errs.ErrInvalid, "%s", locales.WbInvalidEnv())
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
