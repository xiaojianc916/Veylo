// Package view renders the integrations settings: plugins, MCP servers,
// prompt skills and subagent definitions. It copies the data it draws and
// calls back into the feature or the composition root for changes.
package view

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// Sections are the settings page IDs this package renders.
func Sections() []string { return []string{"plugins", "skills", "mcp", "subagents"} }

func Handles(section string) bool {
	for _, s := range Sections() {
		if s == section {
			return true
		}
	}
	return false
}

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
	Settings    string
	// NeedsConsent are permissions the user has not approved yet.
	NeedsConsent []string
}

type Skill struct {
	Name        string
	Description string
	Path        string
	Source      string
	Tools       []string
	Enabled     bool
	Content     string
}

type Agent struct {
	Name         string
	Description  string
	SystemPrompt string
	Source       string
	Path         string
	Model        string
	Mode         string
	Tools        []string
	Disallowed   []string
	MaxSteps     int
	ReadOnly     bool
	Background   bool
}

// MCPServer is one configured server with its live connection status.
type MCPServer struct {
	ID          string
	Name        string
	Command     string
	URL         string
	Args        []string
	Env         map[string]string
	Trusted     bool
	Consented   bool
	Enabled     bool
	Connected   bool
	Tools       int
	StatusError string
	UpdatedAt   time.Time
}

// MCPForm is the add/edit editor's state. Args is one argument per line and
// Env is KEY=VALUE per line, matching what a user would paste.
type MCPForm struct {
	ID      string
	Name    string
	Command string
	URL     string
	Args    string
	Env     string
	Trusted bool
	Enabled bool
}

type Model struct {
	Plugins []Plugin
	Skills  []Skill
	Agents  []Agent
	Servers []MCPServer

	Loading bool
	Error   string
	Message string

	SkillQuery    string
	SelectedSkill string
	SelectedAgent string

	MCPFormOpen bool
	MCPForm     MCPForm

	OnPluginToggle  func(id string, enabled bool)
	OnPluginApprove func(id string)
	// OnPluginSettingsBody renders the settings plugins declare, at the end of
	// the plugins page.
	PluginSettingsBody func(c *ui.Context)
	OnPluginReload     func(id string)
	OnPluginReloadAll  func()
	OnPluginOpenDir    func()
	OnPluginSettings   func(route string)
	OnSkillToggle      func(path string, enabled bool)
	OnMCPNew           func()
	OnMCPEdit          func(id string)
	OnMCPToggle        func(id string, enabled bool)
	OnMCPDelete        func(id string)
	OnMCPConsent       func(id string)
	OnMCPSave          func(form MCPForm)
	OnMCPCancel        func()
	OnRefresh          func()
	OnDismiss          func()
}

func (m *Model) PluginsPage(c *ui.Context) {
	m.page(c, locales.IntegPluginsPageTitle(), locales.IntegPluginsPageDesc(),
		func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.IntegOpenFolder(), Icon: icon.Folder, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnPluginOpenDir != nil {
				m.OnPluginOpenDir()
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.IntegReloadAll(), Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnPluginReloadAll != nil {
				m.OnPluginReloadAll()
			}
		}, func() {
			if m.Loading && len(m.Plugins) == 0 {
				m.loading(c)
				return
			}
			official, runtime := splitPlugins(m.Plugins)
			if len(official) > 0 {
				pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: locales.IntegOfficialSection(), Build: func() {
					for i, plugin := range official {
						plugin := plugin
						if i > 0 {
							pattern.SettingsDivider(c)
						}
						m.pluginRow(c, plugin)
					}
				}})
			}
			pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: locales.IntegRuntimeSection(), Build: func() {
				if len(runtime) == 0 {
					pattern.EmptyState(c, pattern.EmptyStateProps{
						Icon: icon.Plugins, Title: locales.IntegNoPlugins(),
						Description: locales.IntegNoPluginsHint(),
					})
					return
				}
				for i, plugin := range runtime {
					plugin := plugin
					if i > 0 {
						pattern.SettingsDivider(c)
					}
					m.pluginRow(c, plugin)
				}
			}})
			if m.PluginSettingsBody != nil {
				m.PluginSettingsBody(c)
			}
		})
}

func (m *Model) pluginRow(c *ui.Context, plugin Plugin) {
	t := theme.T(c)
	control := func() {
		if plugin.Official {
			settings := plugin.Settings
			btn := comp.Button(c, comp.ButtonProps{Label: locales.IntegSettings(), Icon: icon.Settings, Variant: comp.Secondary, Size: comp.SizeSM})
			if btn.Clicked() && m.OnPluginSettings != nil {
				m.OnPluginSettings(settings)
			}
			return
		}
		if len(plugin.NeedsConsent) > 0 {
			approve := comp.Button(c, comp.ButtonProps{
				Label: locales.IntegApprove(), Icon: icon.Check, Variant: comp.Primary, Size: comp.SizeSM,
			})
			if approve.Clicked() && m.OnPluginApprove != nil {
				m.OnPluginApprove(plugin.ID)
			}
			return
		}
		on := plugin.Enabled
		sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: locales.IntegEnableNamed(plugin.Name)})
		if sw.Changed() && m.OnPluginToggle != nil {
			m.OnPluginToggle(plugin.ID, on)
		}
		btn := comp.Button(c, comp.ButtonProps{Label: locales.IntegReload(), Icon: icon.Refresh, Variant: comp.Ghost, Size: comp.SizeSM})
		if btn.Clicked() && m.OnPluginReload != nil {
			m.OnPluginReload(plugin.ID)
		}
	}
	pattern.SettingsRow(c, pattern.SettingsRowProps{
		Title:       plugin.Name,
		Description: plugin.Description,
		Detail: func() {
			ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Wrap().Children(func() {
				comp.Text(c, comp.TextProps{Text: plugin.Version, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				comp.Text(c, comp.TextProps{Text: plugin.ID, Style: t.Text.Code, Color: t.Color.Fg.Subtle})
				if plugin.Official {
					comp.Badge(c, comp.BadgeProps{Label: locales.IntegOfficialBadge(), Tone: comp.RoleSuccess})
				}
				if len(plugin.NeedsConsent) > 0 {
					comp.Badge(c, comp.BadgeProps{Label: locales.IntegNeedsConsentBadge(), Tone: comp.RoleWarning})
				}
				if !plugin.Loaded && plugin.Enabled && !plugin.Official && len(plugin.NeedsConsent) == 0 {
					comp.Badge(c, comp.BadgeProps{Label: locales.IntegNotLoadedBadge(), Tone: comp.RoleNeutral})
				}
				for _, permission := range plugin.Permissions {
					comp.Badge(c, comp.BadgeProps{Label: permission, Tone: comp.RoleNeutral})
				}
				comp.Text(c, comp.TextProps{
					Text:  locales.IntegCounts(fmt.Sprint(plugin.Tools), fmt.Sprint(plugin.Commands), fmt.Sprint(plugin.Panels)),
					Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
			})
			if plugin.Dir != "" {
				comp.Text(c, comp.TextProps{Text: plugin.Dir, Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1})
			}
			if len(plugin.NeedsConsent) > 0 {
				comp.Text(c, comp.TextProps{
					Text:  locales.IntegNeedsConsentList(strings.Join(plugin.NeedsConsent, ", ")),
					Style: t.Text.Caption, Color: t.Color.Warning.Fg, Selectable: true,
				})
			}
			if plugin.Error != "" {
				comp.Text(c, comp.TextProps{Text: plugin.Error, Style: t.Text.Code, Color: t.Color.Danger.Fg, MaxLines: 6, Selectable: true})
			}
		},
		Control: control,
	})
}

func (m *Model) SkillsPage(c *ui.Context) {
	m.page(c, locales.IntegSkillsPageTitle(), locales.IntegSkillsPageDesc(),
		func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.IntegRefresh(), Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnRefresh != nil {
				m.OnRefresh()
			}
		}, func() {
			t := theme.T(c)
			pattern.SettingsSection(c, pattern.SettingsSectionProps{
				Title: locales.IntegSkillsPageTitle(),
				Action: func() {
					comp.Text(c, comp.TextProps{Text: locales.IntegSkillCount(fmt.Sprint(len(m.filteredSkills()))), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				},
				Build: func() {
					comp.Input(c, comp.InputProps{Value: &m.SkillQuery, Placeholder: locales.IntegSkillSearchPlaceholder(), A11yName: locales.IntegSkillSearchLabel()}).WidthPercent(100)
					if m.Loading && len(m.Skills) == 0 {
						m.loading(c)
						return
					}
					skills := m.filteredSkills()
					if len(skills) == 0 {
						pattern.EmptyState(c, pattern.EmptyStateProps{
							Icon: icon.Package, Title: locales.IntegNoMatchingSkills(),
							Description: locales.IntegNoSkillsHint(),
						})
						return
					}
					for i, skill := range skills {
						skill := skill
						if i > 0 {
							pattern.SettingsDivider(c)
						}
						m.skillRow(c, skill)
					}
				},
			})
		})
}

func (m *Model) skillRow(c *ui.Context, skill Skill) {
	t := theme.T(c)
	label := locales.IntegView()
	if m.SelectedSkill == skill.Path {
		label = locales.IntegCollapse()
	}
	pattern.SettingsRow(c, pattern.SettingsRowProps{
		Title:       skill.Name,
		Description: skill.Description,
		Detail: func() {
			ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Wrap().Children(func() {
				comp.Badge(c, comp.BadgeProps{Label: sourceLabel(skill.Source), Tone: comp.RoleAccent})
				for _, tool := range skill.Tools {
					comp.Badge(c, comp.BadgeProps{Label: tool, Tone: comp.RoleNeutral})
				}
				comp.Text(c, comp.TextProps{Text: skill.Path, Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1, Selectable: true})
			})
		},
		Control: func() {
			on := skill.Enabled
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: locales.IntegEnableSkillNamed(skill.Name)})
			if sw.Changed() && m.OnSkillToggle != nil {
				m.OnSkillToggle(skill.Path, on)
			}
			btn := comp.Button(c, comp.ButtonProps{Label: label, Icon: icon.File, Variant: comp.Ghost, Size: comp.SizeSM})
			if btn.Clicked() {
				if m.SelectedSkill == skill.Path {
					m.SelectedSkill = ""
				} else {
					m.SelectedSkill = skill.Path
				}
			}
		},
	})
	if m.SelectedSkill == skill.Path && skill.Content != "" {
		pattern.SettingsDivider(c)
		ui.Column(c).Padding(t.Space.Px8, pattern.SettingsRowPaddingX).Children(func() {
			ui.Text(c, truncate(skill.Content, 6000)).Font("Consolas").FontSize(t.Text.Code.Size).
				LineHeight(t.Text.Code.LineHeight).TextColor(t.Color.Fg.Default).
				Selectable().Padding(t.Space.Px8).Background(t.Color.Bg.Sunken).
				Radius(t.Radius.Control)
		})
	}
}

func (m *Model) skillCard(c *ui.Context, skill Skill) {
	t := theme.T(c)
	comp.Card(c, comp.CardProps{Padding: t.Space.Px12, Build: func() {
		ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.Package, Size: t.Size.IconMD})
			ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
				ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
					comp.Text(c, comp.TextProps{Text: skill.Name, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default})
					comp.Badge(c, comp.BadgeProps{Label: sourceLabel(skill.Source), Tone: comp.RoleAccent})
				})
				if skill.Description != "" {
					comp.Text(c, comp.TextProps{Text: skill.Description, Style: t.Text.Caption,
						Color: t.Color.Fg.Muted, MaxLines: 2})
				}
			})
			on := skill.Enabled
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: locales.IntegEnableSkillNamed(skill.Name)})
			if sw.Changed() && m.OnSkillToggle != nil {
				m.OnSkillToggle(skill.Path, on)
			}
			label := locales.IntegView()
			if m.SelectedSkill == skill.Path {
				label = locales.IntegCollapse()
			}
			btn := comp.Button(c, comp.ButtonProps{Label: label, Icon: icon.File, Variant: comp.Ghost, Size: comp.SizeSM})
			if btn.Clicked() {
				if m.SelectedSkill == skill.Path {
					m.SelectedSkill = ""
				} else {
					m.SelectedSkill = skill.Path
				}
			}
		})
		comp.Text(c, comp.TextProps{Text: skill.Path, Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
			MaxLines: 1, Selectable: true})
		if len(skill.Tools) > 0 {
			ui.Row(c).Gap(t.Space.Px4).Wrap().Children(func() {
				for _, tool := range skill.Tools {
					comp.Badge(c, comp.BadgeProps{Label: tool, Tone: comp.RoleNeutral})
				}
			})
		}
		if m.SelectedSkill == skill.Path && skill.Content != "" {
			comp.Divider(c, comp.DividerProps{})
			ui.Text(c, truncate(skill.Content, 6000)).Font("Consolas").FontSize(t.Text.Code.Size).
				LineHeight(t.Text.Code.LineHeight).TextColor(t.Color.Fg.Default).
				Selectable().Padding(t.Space.Px8).Background(t.Color.Bg.Sunken).
				Radius(t.Radius.Control)
		}
	}})
}

func (m *Model) MCPPage(c *ui.Context) {
	m.page(c, "MCP", locales.IntegMCPPageDesc(),
		func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.IntegAddServer(), Icon: icon.Plus, Variant: comp.Primary, Size: comp.SizeSM}); btn.Clicked() && m.OnMCPNew != nil {
				m.OnMCPNew()
			}
		}, func() {
			t := theme.T(c)
			if m.MCPFormOpen {
				pattern.SettingsSection(c, pattern.SettingsSectionProps{Build: func() { m.mcpForm(c) }})
			}
			pattern.SettingsSection(c, pattern.SettingsSectionProps{
				Title: locales.IntegServersSection(),
				Action: func() {
					comp.Text(c, comp.TextProps{Text: locales.IntegServerCount(fmt.Sprint(len(m.Servers))), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				},
				Build: func() {
					if m.Loading && len(m.Servers) == 0 {
						m.loading(c)
						return
					}
					if len(m.Servers) == 0 {
						pattern.EmptyState(c, pattern.EmptyStateProps{
							Icon: icon.Plug, Title: locales.IntegNoServers(),
							Description: locales.IntegNoServersHint(),
						})
						return
					}
					for i, server := range m.Servers {
						server := server
						if i > 0 {
							pattern.SettingsDivider(c)
						}
						m.mcpRow(c, server)
					}
				},
			})
		})
}

func (m *Model) mcpRow(c *ui.Context, server MCPServer) {
	t := theme.T(c)
	status, tone := mcpStatus(server)
	pattern.SettingsRow(c, pattern.SettingsRowProps{
		Title:       server.Name,
		Description: commandLine(server),
		Detail: func() {
			ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Wrap().Children(func() {
				comp.Badge(c, comp.BadgeProps{Label: status, Tone: tone, Dot: true})
				if server.StatusError != "" {
					comp.Text(c, comp.TextProps{Text: server.StatusError, Style: t.Text.Caption, Color: t.Color.Danger.Fg, MaxLines: 2})
				}
				if len(server.Env) > 0 {
					keys := make([]string, 0, len(server.Env))
					for key := range server.Env {
						keys = append(keys, key)
					}
					sort.Strings(keys)
					comp.Text(c, comp.TextProps{
						Text: locales.IntegEnvVars(strings.Join(keys, ", ")), Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1,
					})
				}
			})
		},
		Control: func() {
			if !server.Consented {
				approve := comp.Button(c, comp.ButtonProps{
					Label: locales.IntegApprove(), Icon: icon.Check, Variant: comp.Primary, Size: comp.SizeSM,
				})
				if approve.Clicked() && m.OnMCPConsent != nil {
					m.OnMCPConsent(server.ID)
				}
				return
			}
			on := server.Enabled
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: locales.IntegEnableServerNamed(server.Name)})
			if sw.Changed() && m.OnMCPToggle != nil {
				m.OnMCPToggle(server.ID, on)
			}
			edit := comp.Button(c, comp.ButtonProps{Label: locales.IntegEdit(), Icon: icon.Pencil, Variant: comp.Ghost, Size: comp.SizeSM})
			if edit.Clicked() && m.OnMCPEdit != nil {
				m.OnMCPEdit(server.ID)
			}
			del := comp.Button(c, comp.ButtonProps{Label: locales.IntegDelete(), Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM})
			if del.Clicked() && m.OnMCPDelete != nil {
				m.OnMCPDelete(server.ID)
			}
		},
	})
}

func (m *Model) mcpCard(c *ui.Context, server MCPServer) {
	t := theme.T(c)
	comp.Card(c, comp.CardProps{Padding: t.Space.Px12, Build: func() {
		ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.Plug, Size: t.Size.IconMD})
			ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
				ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
					comp.Text(c, comp.TextProps{Text: server.Name, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default})
					status, tone := mcpStatus(server)
					comp.Badge(c, comp.BadgeProps{Label: status, Tone: tone, Dot: true})
				})
				comp.Text(c, comp.TextProps{Text: commandLine(server), Style: t.Text.Code,
					Color: t.Color.Fg.Muted, MaxLines: 1})
			})
			on := server.Enabled
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: locales.IntegEnableServerNamed(server.Name)})
			if sw.Changed() && m.OnMCPToggle != nil {
				m.OnMCPToggle(server.ID, on)
			}
			edit := comp.Button(c, comp.ButtonProps{Label: locales.IntegEdit(), Icon: icon.Pencil, Variant: comp.Ghost, Size: comp.SizeSM})
			if edit.Clicked() && m.OnMCPEdit != nil {
				m.OnMCPEdit(server.ID)
			}
			del := comp.Button(c, comp.ButtonProps{Label: locales.IntegDelete(), Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM})
			if del.Clicked() && m.OnMCPDelete != nil {
				m.OnMCPDelete(server.ID)
			}
		})
		if server.StatusError != "" {
			comp.Text(c, comp.TextProps{Text: server.StatusError, Style: t.Text.Caption,
				Color: t.Color.Danger.Fg, MaxLines: 3})
		}
		if len(server.Env) > 0 {
			keys := make([]string, 0, len(server.Env))
			for key := range server.Env {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			comp.Text(c, comp.TextProps{Text: locales.IntegEnvVars(strings.Join(keys, ", ")),
				Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1})
		}
	}})
}

func (m *Model) mcpForm(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Padding(t.Space.Px16).Gap(t.Space.Px12).Children(func() {
		title := locales.IntegAddMCPTitle()
		if m.MCPForm.ID != "" {
			title = locales.IntegEditMCPTitle()
		}
		comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		pattern.FormField(c, pattern.FormFieldProps{Label: locales.IntegFieldName(), Required: true,
			Help: locales.IntegFieldNameHelp(),
			Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.MCPForm.Name, Placeholder: "github", A11yName: locales.IntegServerNameLabel()})
			}})
		pattern.FormField(c, pattern.FormFieldProps{Label: locales.IntegFieldCommand(),
			Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.MCPForm.Command, Placeholder: "npx", A11yName: locales.IntegLaunchCommandLabel()})
			}})
		pattern.FormField(c, pattern.FormFieldProps{Label: locales.IntegFieldURL(), Help: locales.IntegFieldURLHelp(),
			Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.MCPForm.URL, Placeholder: "https://mcp.example.com/mcp", A11yName: locales.IntegFieldURL()})
			}})
		pattern.FormField(c, pattern.FormFieldProps{Label: locales.IntegFieldArgs(), Help: locales.IntegArgsHelp(),
			Build: func() {
				comp.TextArea(c, comp.TextAreaProps{Value: &m.MCPForm.Args, Placeholder: "-y\n@modelcontextprotocol/server-github",
					MinHeight: t.Space.Px64, A11yName: locales.IntegArgsLabel()})
			}})
		pattern.FormField(c, pattern.FormFieldProps{Label: locales.IntegFieldEnv(), Help: locales.IntegEnvHelp(),
			Build: func() {
				comp.TextArea(c, comp.TextAreaProps{Value: &m.MCPForm.Env, Placeholder: "GITHUB_TOKEN=…",
					MinHeight: t.Space.Px64, A11yName: locales.IntegEnvLabel()})
			}})
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			comp.Switch(c, comp.SwitchProps{On: &m.MCPForm.Enabled, A11yName: locales.IntegEnable()})
			comp.Text(c, comp.TextProps{Text: locales.IntegEnable(), Style: t.Text.Body, Color: t.Color.Fg.Default})
		})
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			comp.Switch(c, comp.SwitchProps{On: &m.MCPForm.Trusted, A11yName: locales.IntegTrusted()})
			comp.Text(c, comp.TextProps{Text: locales.IntegTrusted(), Style: t.Text.Body, Color: t.Color.Fg.Default})
		})
		ui.Row(c).Gap(t.Space.Px6).Children(func() {
			cancel := comp.Button(c, comp.ButtonProps{Label: locales.IntegCancel(), Variant: comp.Ghost})
			if cancel.Clicked() && m.OnMCPCancel != nil {
				m.OnMCPCancel()
			}
			save := comp.Button(c, comp.ButtonProps{Label: locales.IntegSave(), Variant: comp.Primary})
			if save.Clicked() && m.OnMCPSave != nil {
				m.OnMCPSave(m.MCPForm)
			}
		})
	})
}

func (m *Model) AgentsPage(c *ui.Context) {
	m.page(c, locales.IntegAgentsPageTitle(), locales.IntegAgentsPageDesc(),
		func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: locales.IntegRefresh(), Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnRefresh != nil {
				m.OnRefresh()
			}
		}, func() {
			t := theme.T(c)
			pattern.SettingsSection(c, pattern.SettingsSectionProps{
				Title: locales.IntegAgentsSection(),
				Action: func() {
					comp.Text(c, comp.TextProps{Text: locales.IntegAgentCount(fmt.Sprint(len(m.Agents))), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				},
				Build: func() {
					if m.Loading && len(m.Agents) == 0 {
						m.loading(c)
						return
					}
					if len(m.Agents) == 0 {
						pattern.EmptyState(c, pattern.EmptyStateProps{
							Icon: icon.Cpu, Title: locales.IntegNoAgents(),
							Description: locales.IntegNoAgentsHint(),
						})
						return
					}
					for i, agent := range m.Agents {
						agent := agent
						if i > 0 {
							pattern.SettingsDivider(c)
						}
						m.agentRow(c, agent)
					}
				},
			})
		})
}

func (m *Model) agentRow(c *ui.Context, agent Agent) {
	t := theme.T(c)
	label := locales.IntegViewPrompt()
	if m.SelectedAgent == agent.Name {
		label = locales.IntegCollapse()
	}
	pattern.SettingsRow(c, pattern.SettingsRowProps{
		Title:       agent.Name,
		Description: agent.Description,
		Detail: func() {
			ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Wrap().Children(func() {
				comp.Badge(c, comp.BadgeProps{Label: sourceLabel(agent.Source), Tone: comp.RoleAccent})
				if agent.ReadOnly {
					comp.Badge(c, comp.BadgeProps{Label: locales.IntegReadOnly(), Tone: comp.RoleNeutral})
				}
				if agent.Background {
					comp.Badge(c, comp.BadgeProps{Label: locales.IntegBackground(), Tone: comp.RoleInfo})
				}
				for _, tool := range agent.Tools {
					comp.Badge(c, comp.BadgeProps{Label: tool, Tone: comp.RoleNeutral})
				}
				for _, tool := range agent.Disallowed {
					comp.Badge(c, comp.BadgeProps{Label: locales.IntegDisallowedTool(tool), Tone: comp.RoleDanger})
				}
				facts := []string{}
				if agent.Model != "" {
					facts = append(facts, locales.IntegModelFact(agent.Model))
				}
				if agent.Mode != "" {
					facts = append(facts, locales.IntegModeFact(agent.Mode))
				}
				if agent.MaxSteps > 0 {
					facts = append(facts, locales.IntegMaxSteps(fmt.Sprint(agent.MaxSteps)))
				}
				if agent.Path != "" {
					facts = append(facts, agent.Path)
				}
				if len(facts) > 0 {
					comp.Text(c, comp.TextProps{Text: strings.Join(facts, " · "), Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1})
				}
			})
		},
		Control: func() {
			btn := comp.Button(c, comp.ButtonProps{Label: label, Icon: icon.File, Variant: comp.Ghost, Size: comp.SizeSM})
			if btn.Clicked() {
				if m.SelectedAgent == agent.Name {
					m.SelectedAgent = ""
				} else {
					m.SelectedAgent = agent.Name
				}
			}
		},
	})
	if m.SelectedAgent == agent.Name && agent.SystemPrompt != "" {
		pattern.SettingsDivider(c)
		ui.Column(c).Padding(t.Space.Px8, pattern.SettingsRowPaddingX).Children(func() {
			ui.Text(c, truncate(agent.SystemPrompt, 6000)).Font("Consolas").FontSize(t.Text.Code.Size).
				LineHeight(t.Text.Code.LineHeight).TextColor(t.Color.Fg.Default).
				Selectable().Padding(t.Space.Px8).Background(t.Color.Bg.Sunken).
				Radius(t.Radius.Control)
		})
	}
}

func (m *Model) agentCard(c *ui.Context, agent Agent) {
	t := theme.T(c)
	comp.Card(c, comp.CardProps{Padding: t.Space.Px12, Build: func() {
		ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
			comp.Icon(c, comp.IconProps{Name: icon.Cpu, Size: t.Size.IconMD})
			ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
				ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
					comp.Text(c, comp.TextProps{Text: agent.Name, Style: t.Text.BodyStrong, Color: t.Color.Fg.Default})
					comp.Badge(c, comp.BadgeProps{Label: sourceLabel(agent.Source), Tone: comp.RoleAccent})
					if agent.ReadOnly {
						comp.Badge(c, comp.BadgeProps{Label: locales.IntegReadOnly(), Tone: comp.RoleNeutral})
					}
					if agent.Background {
						comp.Badge(c, comp.BadgeProps{Label: locales.IntegBackground(), Tone: comp.RoleInfo})
					}
				})
				if agent.Description != "" {
					comp.Text(c, comp.TextProps{Text: agent.Description, Style: t.Text.Caption,
						Color: t.Color.Fg.Muted, MaxLines: 2})
				}
			})
			label := locales.IntegViewPrompt()
			if m.SelectedAgent == agent.Name {
				label = locales.IntegCollapse()
			}
			btn := comp.Button(c, comp.ButtonProps{Label: label, Icon: icon.File, Variant: comp.Ghost, Size: comp.SizeSM})
			if btn.Clicked() {
				if m.SelectedAgent == agent.Name {
					m.SelectedAgent = ""
				} else {
					m.SelectedAgent = agent.Name
				}
			}
		})
		facts := []string{}
		if agent.Model != "" {
			facts = append(facts, locales.IntegModelFact(agent.Model))
		}
		if agent.Mode != "" {
			facts = append(facts, locales.IntegModeFact(agent.Mode))
		}
		if agent.MaxSteps > 0 {
			facts = append(facts, locales.IntegMaxSteps(fmt.Sprint(agent.MaxSteps)))
		}
		if agent.Path != "" {
			facts = append(facts, agent.Path)
		}
		if len(facts) > 0 {
			comp.Text(c, comp.TextProps{Text: strings.Join(facts, " · "), Style: t.Text.Caption,
				Color: t.Color.Fg.Subtle, MaxLines: 1})
		}
		if len(agent.Tools) > 0 || len(agent.Disallowed) > 0 {
			ui.Row(c).Gap(t.Space.Px4).Wrap().Children(func() {
				for _, tool := range agent.Tools {
					comp.Badge(c, comp.BadgeProps{Label: tool, Tone: comp.RoleNeutral})
				}
				for _, tool := range agent.Disallowed {
					comp.Badge(c, comp.BadgeProps{Label: locales.IntegDisallowedTool(tool), Tone: comp.RoleDanger})
				}
			})
		}
		if m.SelectedAgent == agent.Name && agent.SystemPrompt != "" {
			comp.Divider(c, comp.DividerProps{})
			ui.Text(c, truncate(agent.SystemPrompt, 6000)).Font("Consolas").FontSize(t.Text.Code.Size).
				LineHeight(t.Text.Code.LineHeight).TextColor(t.Color.Fg.Default).
				Selectable().Padding(t.Space.Px8).Background(t.Color.Bg.Sunken).
				Radius(t.Radius.Control)
		}
	}})
}

// page is the one settings frame, so plugin, skill and MCP content all sit in
// the same centered column.
func (m *Model) page(c *ui.Context, title, description string, action func(), body func()) {
	pattern.SettingsPage(c, pattern.SettingsPageProps{
		Title:       title,
		Description: description,
		Action:      action,
		Body: func() {
			m.banners(c)
			body()
		},
	})
}

func (m *Model) banners(c *ui.Context) {
	if m.Message != "" {
		pattern.Banner(c, pattern.BannerProps{Title: locales.IntegSavedBanner(), Text: m.Message, Tone: comp.RoleSuccess, OnDismiss: m.OnDismiss})
	}
	if m.Error != "" {
		pattern.Banner(c, pattern.BannerProps{Title: locales.IntegCannotContinue(), Text: m.Error, Tone: comp.RoleDanger, OnDismiss: m.OnDismiss})
	}
}

func (m *Model) section(c *ui.Context, title string, build func()) {
	t := theme.T(c)
	comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Label, Color: t.Color.Fg.Muted})
	ui.Column(c).Gap(t.Space.Px6).Children(build)
}

func (m *Model) loading(c *ui.Context) {
	t := theme.T(c)
	ui.Row(c).Gap(t.Space.Px8).AlignItems(ui.Center).Children(func() {
		comp.Spinner(c, comp.SpinnerProps{})
		comp.Text(c, comp.TextProps{Text: locales.IntegLoading(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	})
}

func (m *Model) filteredSkills() []Skill {
	query := strings.ToLower(strings.TrimSpace(m.SkillQuery))
	if query == "" {
		return m.Skills
	}
	out := make([]Skill, 0, len(m.Skills))
	for _, skill := range m.Skills {
		if strings.Contains(strings.ToLower(skill.Name+" "+skill.Description+" "+skill.Path), query) {
			out = append(out, skill)
		}
	}
	return out
}

func splitPlugins(plugins []Plugin) (official, runtime []Plugin) {
	for _, plugin := range plugins {
		if plugin.Official {
			official = append(official, plugin)
		} else {
			runtime = append(runtime, plugin)
		}
	}
	return official, runtime
}

func mcpStatus(server MCPServer) (string, comp.Role) {
	if !server.Consented {
		return locales.IntegPendingConsent(), comp.RoleWarning
	}
	switch {
	case !server.Enabled:
		return locales.IntegStatusDisabled(), comp.RoleNeutral
	case server.StatusError != "":
		return locales.IntegStatusFailed(), comp.RoleDanger
	case server.Connected:
		if server.Tools > 0 {
			return locales.IntegStatusConnectedTools(fmt.Sprint(server.Tools)), comp.RoleSuccess
		}
		return locales.IntegStatusConnected(), comp.RoleSuccess
	default:
		return locales.IntegStatusDisconnected(), comp.RoleNeutral
	}
}

func sourceLabel(source string) string {
	switch source {
	case "user":
		return locales.IntegSourceUser()
	case "workspace":
		return locales.IntegSourceWorkspace()
	case "built-in":
		return locales.IntegSourceBuiltin()
	}
	if source == "" {
		return locales.IntegSourceBuiltin()
	}
	return source
}

func commandLine(server MCPServer) string {
	parts := append([]string{server.Command}, server.Args...)
	return strings.Join(parts, " ")
}

func truncate(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "\n…"
}
