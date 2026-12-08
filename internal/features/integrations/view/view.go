// Package view renders the integrations settings: plugins, MCP servers,
// prompt skills and subagent definitions. It reads the signals the feature
// Model owns and calls back into the feature or the composition root for
// changes.
package view

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
	ID            string
	Name          string
	Command       string
	URL           string
	Args          []string
	Env           map[string]string
	Trusted       bool
	Consented     bool
	OAuthTokenURL string
	OAuthClientID string
	OAuthScopes   []string
	Enabled       bool
	Connected     bool
	Tools         int
	StatusError   string
	UpdatedAt     time.Time
}

// MCPFormState is the add/edit editor's state. Args is one argument per line
// and Env is KEY=VALUE per line, matching what a user would paste.
type MCPFormState struct {
	ID                *ui.Signal[string]
	Name              *ui.Signal[string]
	Command           *ui.Signal[string]
	URL               *ui.Signal[string]
	Args              *ui.Signal[string]
	Env               *ui.Signal[string]
	Trusted           *ui.Signal[bool]
	OAuthTokenURL     *ui.Signal[string]
	OAuthClientID     *ui.Signal[string]
	OAuthClientSecret *ui.Signal[string]
	OAuthScopes       *ui.Signal[string]
	Enabled           *ui.Signal[bool]
}

// MCPFormValues is a plain snapshot of the editor.
type MCPFormValues struct {
	ID                string
	Name              string
	Command           string
	URL               string
	Args              string
	Env               string
	Trusted           bool
	OAuthTokenURL     string
	OAuthClientID     string
	OAuthClientSecret string
	OAuthScopes       string
	Enabled           bool
}

// NewMCPForm returns the editor state with its signals made.
func NewMCPForm() *MCPFormState {
	f := &MCPFormState{}
	f.ensure()
	return f
}

func (f *MCPFormState) ensure() {
	if f.ID == nil {
		f.ID = ui.NewSignal("")
	}
	if f.Name == nil {
		f.Name = ui.NewSignal("")
	}
	if f.Command == nil {
		f.Command = ui.NewSignal("")
	}
	if f.URL == nil {
		f.URL = ui.NewSignal("")
	}
	if f.Args == nil {
		f.Args = ui.NewSignal("")
	}
	if f.Env == nil {
		f.Env = ui.NewSignal("")
	}
	if f.Trusted == nil {
		f.Trusted = ui.NewSignal(false)
	}
	if f.OAuthTokenURL == nil {
		f.OAuthTokenURL = ui.NewSignal("")
	}
	if f.OAuthClientID == nil {
		f.OAuthClientID = ui.NewSignal("")
	}
	if f.OAuthClientSecret == nil {
		f.OAuthClientSecret = ui.NewSignal("")
	}
	if f.OAuthScopes == nil {
		f.OAuthScopes = ui.NewSignal("")
	}
	if f.Enabled == nil {
		f.Enabled = ui.NewSignal(false)
	}
}

// SetValues loads the editor from a snapshot. Call it on the UI thread before
// showing the form.
func (f *MCPFormState) SetValues(v MCPFormValues) {
	f.ensure()
	f.ID.Set(v.ID)
	f.Name.Set(v.Name)
	f.Command.Set(v.Command)
	f.URL.Set(v.URL)
	f.Args.Set(v.Args)
	f.Env.Set(v.Env)
	f.Trusted.Set(v.Trusted)
	f.OAuthTokenURL.Set(v.OAuthTokenURL)
	f.OAuthClientID.Set(v.OAuthClientID)
	f.OAuthClientSecret.Set(v.OAuthClientSecret)
	f.OAuthScopes.Set(v.OAuthScopes)
	f.Enabled.Set(v.Enabled)
}

// Values returns the editor's current contents.
func (f *MCPFormState) Values() MCPFormValues {
	f.ensure()
	return MCPFormValues{
		ID: f.ID.Peek(), Name: f.Name.Peek(), Command: f.Command.Peek(), URL: f.URL.Peek(),
		Args: f.Args.Peek(), Env: f.Env.Peek(), Trusted: f.Trusted.Peek(),
		OAuthTokenURL: f.OAuthTokenURL.Peek(), OAuthClientID: f.OAuthClientID.Peek(),
		OAuthClientSecret: f.OAuthClientSecret.Peek(), OAuthScopes: f.OAuthScopes.Peek(),
		Enabled: f.Enabled.Peek(),
	}
}

// Model is the management pages' state. The app owns it and writes its signals
// on the UI thread; the view only reads them.
type Model struct {
	Plugins *ui.Signal[[]Plugin]
	Skills  *ui.Signal[[]Skill]
	Agents  *ui.Signal[[]Agent]
	Servers *ui.Signal[[]MCPServer]

	Loading *ui.Signal[bool]
	Error   *ui.Signal[string]
	Message *ui.Signal[string]

	SkillQuery    *ui.Signal[string]
	SelectedSkill *ui.Signal[string]
	SelectedAgent *ui.Signal[string]

	MCPFormOpen *ui.Signal[bool]
	MCPForm     *MCPFormState

	OnPluginToggle  func(id string, enabled bool)
	OnPluginApprove func(id string)
	// OnPluginSettingsBody renders the settings plugins declare, at the end of
	// the plugins page.
	PluginSettingsBody func()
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
	OnMCPSave          func(form MCPFormValues)
	OnMCPCancel        func()
	OnRefresh          func()
	OnDismiss          func()
}

// NewModel returns a Model with its signals made.
func NewModel() *Model {
	m := &Model{MCPForm: NewMCPForm()}
	m.ensure()
	return m
}

// ensure makes the signals a zero Model lacks, so a struct literal works as
// well as NewModel.
func (m *Model) ensure() {
	if m.Plugins == nil {
		m.Plugins = ui.NewSignalFunc([]Plugin(nil), nil)
	}
	if m.Skills == nil {
		m.Skills = ui.NewSignalFunc([]Skill(nil), nil)
	}
	if m.Agents == nil {
		m.Agents = ui.NewSignalFunc([]Agent(nil), nil)
	}
	if m.Servers == nil {
		m.Servers = ui.NewSignalFunc([]MCPServer(nil), nil)
	}
	if m.Loading == nil {
		m.Loading = ui.NewSignal(false)
	}
	if m.Error == nil {
		m.Error = ui.NewSignal("")
	}
	if m.Message == nil {
		m.Message = ui.NewSignal("")
	}
	if m.SkillQuery == nil {
		m.SkillQuery = ui.NewSignal("")
	}
	if m.SelectedSkill == nil {
		m.SelectedSkill = ui.NewSignal("")
	}
	if m.SelectedAgent == nil {
		m.SelectedAgent = ui.NewSignal("")
	}
	if m.MCPFormOpen == nil {
		m.MCPFormOpen = ui.NewSignal(false)
	}
	if m.MCPForm == nil {
		m.MCPForm = NewMCPForm()
	}
	m.MCPForm.ensure()
}

func (m *Model) PluginsPage() {
	m.ensure()
	m.page(locales.IntegPluginsPageTitle(), locales.IntegPluginsPageDesc(),
		func() {
			open := comp.Button(comp.ButtonProps{Label: locales.IntegOpenFolder(), Icon: icon.Folder, Variant: comp.Secondary, Size: comp.SizeSM})
			open.OnClick(func() {
				if m.OnPluginOpenDir != nil {
					m.OnPluginOpenDir()
				}
			})
			reload := comp.Button(comp.ButtonProps{Label: locales.IntegReloadAll(), Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM})
			reload.OnClick(func() {
				if m.OnPluginReloadAll != nil {
					m.OnPluginReloadAll()
				}
			})
		}, func() {
			ui.Dynamic(func() { m.pluginsBody() })
		})
}

func (m *Model) pluginsBody() {
	plugins := m.Plugins.Get()
	if m.Loading.Get() && len(plugins) == 0 {
		m.loading()
		return
	}
	official, runtime := splitPlugins(plugins)
	if len(official) > 0 {
		pattern.SettingsSection(pattern.SettingsSectionProps{Title: locales.IntegOfficialSection(), Build: func() {
			for i, plugin := range official {
				if i > 0 {
					pattern.SettingsDivider()
				}
				m.pluginRow(plugin)
			}
		}})
	}
	pattern.SettingsSection(pattern.SettingsSectionProps{Title: locales.IntegRuntimeSection(), Build: func() {
		if len(runtime) == 0 {
			pattern.EmptyState(pattern.EmptyStateProps{
				Icon: icon.Plugins, Title: locales.IntegNoPlugins(),
				Description: locales.IntegNoPluginsHint(),
			})
			return
		}
		for i, plugin := range runtime {
			if i > 0 {
				pattern.SettingsDivider()
			}
			m.pluginRow(plugin)
		}
	}})
	if m.PluginSettingsBody != nil {
		m.PluginSettingsBody()
	}
}

func (m *Model) pluginRow(plugin Plugin) {
	t := theme.T()
	control := func() {
		if plugin.Official {
			settings := plugin.Settings
			btn := comp.Button(comp.ButtonProps{Label: locales.IntegSettings(), Icon: icon.Settings, Variant: comp.Secondary, Size: comp.SizeSM})
			btn.OnClick(func() {
				if m.OnPluginSettings != nil {
					m.OnPluginSettings(settings)
				}
			})
			return
		}
		if len(plugin.NeedsConsent) > 0 {
			approve := comp.Button(comp.ButtonProps{
				Label: locales.IntegApprove(), Icon: icon.Check, Variant: comp.Primary, Size: comp.SizeSM,
			})
			approve.OnClick(func() {
				if m.OnPluginApprove != nil {
					m.OnPluginApprove(plugin.ID)
				}
			})
			return
		}
		on := ui.NewSignal(plugin.Enabled)
		sw := ui.Switch(on, "").Label(locales.IntegEnableNamed(plugin.Name))
		sw.OnChange(func() {
			if m.OnPluginToggle != nil {
				m.OnPluginToggle(plugin.ID, on.Peek())
			}
		})
		btn := comp.Button(comp.ButtonProps{Label: locales.IntegReload(), Icon: icon.Refresh, Variant: comp.Ghost, Size: comp.SizeSM})
		btn.OnClick(func() {
			if m.OnPluginReload != nil {
				m.OnPluginReload(plugin.ID)
			}
		})
	}
	pattern.SettingsRow(pattern.SettingsRowProps{
		Title:       plugin.Name,
		Description: plugin.Description,
		Detail: func() {
			ui.Row().Style(style.Gap(t.Space.Px6), style.Align(style.Center), style.Wrap(true)).Children(func() {
				comp.Text(comp.TextProps{Text: plugin.Version, Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				comp.Text(comp.TextProps{Text: plugin.ID, Style: t.Text.Code, Color: t.Color.Fg.Subtle})
				if plugin.Official {
					comp.Badge(comp.BadgeProps{Label: locales.IntegOfficialBadge(), Tone: comp.RoleSuccess})
				}
				if len(plugin.NeedsConsent) > 0 {
					comp.Badge(comp.BadgeProps{Label: locales.IntegNeedsConsentBadge(), Tone: comp.RoleWarning})
				}
				if !plugin.Loaded && plugin.Enabled && !plugin.Official && len(plugin.NeedsConsent) == 0 {
					comp.Badge(comp.BadgeProps{Label: locales.IntegNotLoadedBadge(), Tone: comp.RoleNeutral})
				}
				for _, permission := range plugin.Permissions {
					comp.Badge(comp.BadgeProps{Label: permission, Tone: comp.RoleNeutral})
				}
				comp.Text(comp.TextProps{
					Text:  locales.IntegCounts(fmt.Sprint(plugin.Tools), fmt.Sprint(plugin.Commands), fmt.Sprint(plugin.Panels)),
					Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
			})
			if plugin.Dir != "" {
				comp.Text(comp.TextProps{Text: plugin.Dir, Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1})
			}
			if len(plugin.NeedsConsent) > 0 {
				comp.Text(comp.TextProps{
					Text:  locales.IntegNeedsConsentList(strings.Join(plugin.NeedsConsent, ", ")),
					Style: t.Text.Caption, Color: t.Color.Warning.Fg, Selectable: true,
				})
			}
			if plugin.Error != "" {
				comp.Text(comp.TextProps{Text: plugin.Error, Style: t.Text.Code, Color: t.Color.Danger.Fg, MaxLines: 6, Selectable: true})
			}
		},
		Control: control,
	})
}

func (m *Model) SkillsPage() {
	m.ensure()
	t := theme.T()
	m.page(locales.IntegSkillsPageTitle(), locales.IntegSkillsPageDesc(),
		func() {
			btn := comp.Button(comp.ButtonProps{Label: locales.IntegRefresh(), Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM})
			btn.OnClick(func() {
				if m.OnRefresh != nil {
					m.OnRefresh()
				}
			})
		}, func() {
			pattern.SettingsSection(pattern.SettingsSectionProps{
				Title: locales.IntegSkillsPageTitle(),
				Action: func() {
					ui.Dynamic(func() {
						comp.Text(comp.TextProps{
							Text:  locales.IntegSkillCount(fmt.Sprint(len(m.filteredSkills()))),
							Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
						})
					})
				},
				Build: func() {
					// The field stays mounted while the list under it follows
					// the query, so typing never loses the caret.
					comp.Input(comp.InputProps{
						Value: m.SkillQuery, Placeholder: locales.IntegSkillSearchPlaceholder(),
						A11yName: locales.IntegSkillSearchLabel(),
					}).Style(style.Width(style.Percent(100)))
					ui.Dynamic(func() { m.skillsBody() })
				},
			})
		})
}

func (m *Model) skillsBody() {
	if m.Loading.Get() && len(m.Skills.Get()) == 0 {
		m.loading()
		return
	}
	skills := m.filteredSkills()
	if len(skills) == 0 {
		pattern.EmptyState(pattern.EmptyStateProps{
			Icon: icon.Package, Title: locales.IntegNoMatchingSkills(),
			Description: locales.IntegNoSkillsHint(),
		})
		return
	}
	for i, skill := range skills {
		if i > 0 {
			pattern.SettingsDivider()
		}
		m.skillRow(skill)
	}
}

func (m *Model) skillRow(skill Skill) {
	t := theme.T()
	selected := m.SelectedSkill
	path := skill.Path
	pattern.SettingsRow(pattern.SettingsRowProps{
		Title:       skill.Name,
		Description: skill.Description,
		Detail: func() {
			ui.Row().Style(style.Gap(t.Space.Px6), style.Align(style.Center), style.Wrap(true)).Children(func() {
				comp.Badge(comp.BadgeProps{Label: sourceLabel(skill.Source), Tone: comp.RoleAccent})
				for _, tool := range skill.Tools {
					comp.Badge(comp.BadgeProps{Label: tool, Tone: comp.RoleNeutral})
				}
				comp.Text(comp.TextProps{Text: skill.Path, Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1, Selectable: true})
			})
		},
		Control: func() {
			on := ui.NewSignal(skill.Enabled)
			sw := ui.Switch(on, "").Label(locales.IntegEnableSkillNamed(skill.Name))
			sw.OnChange(func() {
				if m.OnSkillToggle != nil {
					m.OnSkillToggle(skill.Path, on.Peek())
				}
			})
			// The button reads the selection, so its word follows the panel
			// this row shows.
			ui.Dynamic(func() {
				label := locales.IntegView()
				if selected.Get() == path {
					label = locales.IntegCollapse()
				}
				btn := comp.Button(comp.ButtonProps{Label: label, Icon: icon.File, Variant: comp.Ghost, Size: comp.SizeSM})
				btn.OnClick(func() {
					if selected.Get() == path {
						selected.Set("")
					} else {
						selected.Set(path)
					}
				})
			})
		},
	})
	ui.Show(func() bool { return selected.Get() == path && skill.Content != "" }, func() {
		pattern.SettingsDivider()
		ui.Column().Style(style.Padding(t.Space.Px8, pattern.SettingsRowPaddingX)).Children(func() {
			ui.Text(truncate(skill.Content, 6000)).Style(style.Font("Consolas"), style.FontSize(t.Text.Code.Size), style.LineHeight(t.Text.Code.LineHeight), style.TextColor(t.Color.Fg.Default), style.Padding(t.Space.Px8), style.Background(t.Color.Bg.Sunken), style.Radius(t.Radius.Control)).Selectable()
		})
	})
}

func (m *Model) MCPPage() {
	m.ensure()
	t := theme.T()
	m.page("MCP", locales.IntegMCPPageDesc(),
		func() {
			btn := comp.Button(comp.ButtonProps{Label: locales.IntegAddServer(), Icon: icon.Plus, Variant: comp.Primary, Size: comp.SizeSM})
			btn.OnClick(func() {
				if m.OnMCPNew != nil {
					m.OnMCPNew()
				}
			})
		}, func() {
			ui.Show(func() bool { return m.MCPFormOpen.Get() }, func() {
				pattern.SettingsSection(pattern.SettingsSectionProps{Build: func() { m.mcpForm() }})
			})
			pattern.SettingsSection(pattern.SettingsSectionProps{
				Title: locales.IntegServersSection(),
				Action: func() {
					ui.Dynamic(func() {
						comp.Text(comp.TextProps{
							Text:  locales.IntegServerCount(fmt.Sprint(len(m.Servers.Get()))),
							Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
						})
					})
				},
				Build: func() {
					ui.Dynamic(func() { m.serversBody() })
				},
			})
		})
}

func (m *Model) serversBody() {
	servers := m.Servers.Get()
	if m.Loading.Get() && len(servers) == 0 {
		m.loading()
		return
	}
	if len(servers) == 0 {
		pattern.EmptyState(pattern.EmptyStateProps{
			Icon: icon.Plug, Title: locales.IntegNoServers(),
			Description: locales.IntegNoServersHint(),
		})
		return
	}
	for i, server := range servers {
		if i > 0 {
			pattern.SettingsDivider()
		}
		m.mcpRow(server)
	}
}

func (m *Model) mcpRow(server MCPServer) {
	t := theme.T()
	status, tone := mcpStatus(server)
	pattern.SettingsRow(pattern.SettingsRowProps{
		Title:       server.Name,
		Description: commandLine(server),
		Detail: func() {
			ui.Row().Style(style.Gap(t.Space.Px6), style.Align(style.Center), style.Wrap(true)).Children(func() {
				comp.Badge(comp.BadgeProps{Label: status, Tone: tone, Dot: true})
				if server.StatusError != "" {
					comp.Text(comp.TextProps{Text: server.StatusError, Style: t.Text.Caption, Color: t.Color.Danger.Fg, MaxLines: 2})
				}
				if len(server.Env) > 0 {
					keys := make([]string, 0, len(server.Env))
					for key := range server.Env {
						keys = append(keys, key)
					}
					sort.Strings(keys)
					comp.Text(comp.TextProps{
						Text: locales.IntegEnvVars(strings.Join(keys, ", ")), Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1,
					})
				}
			})
		},
		Control: func() {
			if !server.Consented {
				approve := comp.Button(comp.ButtonProps{
					Label: locales.IntegApprove(), Icon: icon.Check, Variant: comp.Primary, Size: comp.SizeSM,
				})
				approve.OnClick(func() {
					if m.OnMCPConsent != nil {
						m.OnMCPConsent(server.ID)
					}
				})
				return
			}
			on := ui.NewSignal(server.Enabled)
			sw := ui.Switch(on, "").Label(locales.IntegEnableServerNamed(server.Name))
			sw.OnChange(func() {
				if m.OnMCPToggle != nil {
					m.OnMCPToggle(server.ID, on.Peek())
				}
			})
			edit := comp.Button(comp.ButtonProps{Label: locales.IntegEdit(), Icon: icon.Pencil, Variant: comp.Ghost, Size: comp.SizeSM})
			edit.OnClick(func() {
				if m.OnMCPEdit != nil {
					m.OnMCPEdit(server.ID)
				}
			})
			del := comp.Button(comp.ButtonProps{Label: locales.IntegDelete(), Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM})
			del.OnClick(func() {
				if m.OnMCPDelete != nil {
					m.OnMCPDelete(server.ID)
				}
			})
		},
	})
}

func (m *Model) mcpForm() {
	f := m.MCPForm
	t := theme.T()
	ui.Column().Style(style.Padding(t.Space.Px16), style.Gap(t.Space.Px12)).Children(func() {
		ui.Dynamic(func() {
			title := locales.IntegAddMCPTitle()
			if f.ID.Get() != "" {
				title = locales.IntegEditMCPTitle()
			}
			comp.Text(comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		})
		pattern.FormField(pattern.FormFieldProps{Label: locales.IntegFieldName(), Required: true,
			Help: locales.IntegFieldNameHelp(),
			Build: func() {
				comp.Input(comp.InputProps{Value: f.Name, Placeholder: "github", A11yName: locales.IntegServerNameLabel()})
			}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.IntegFieldCommand(),
			Build: func() {
				comp.Input(comp.InputProps{Value: f.Command, Placeholder: "npx", A11yName: locales.IntegLaunchCommandLabel()})
			}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.IntegFieldURL(), Help: locales.IntegFieldURLHelp(),
			Build: func() {
				comp.Input(comp.InputProps{Value: f.URL, Placeholder: "https://mcp.example.com/mcp", A11yName: locales.IntegFieldURL()})
			}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.IntegFieldOAuthURL(), Help: locales.IntegFieldOAuthURLHelp(),
			Build: func() {
				comp.Input(comp.InputProps{Value: f.OAuthTokenURL, Placeholder: "https://auth.example.com/token", A11yName: locales.IntegFieldOAuthURL()})
			}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.IntegFieldOAuthClient(),
			Build: func() {
				comp.Input(comp.InputProps{Value: f.OAuthClientID, A11yName: locales.IntegFieldOAuthClient()})
			}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.IntegFieldOAuthSecret(),
			Build: func() {
				comp.Input(comp.InputProps{Value: f.OAuthClientSecret, A11yName: locales.IntegFieldOAuthSecret()})
			}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.IntegFieldOAuthScopes(), Help: locales.IntegOAuthScopesHelp(),
			Build: func() {
				comp.Input(comp.InputProps{Value: f.OAuthScopes, Placeholder: "read write", A11yName: locales.IntegFieldOAuthScopes()})
			}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.IntegFieldArgs(), Help: locales.IntegArgsHelp(),
			Build: func() {
				comp.TextArea(comp.TextAreaProps{Value: f.Args, Placeholder: "-y\n@modelcontextprotocol/server-github",
					MinHeight: t.Space.Px64, A11yName: locales.IntegArgsLabel()})
			}})
		pattern.FormField(pattern.FormFieldProps{Label: locales.IntegFieldEnv(), Help: locales.IntegEnvHelp(),
			Build: func() {
				comp.TextArea(comp.TextAreaProps{Value: f.Env, Placeholder: "GITHUB_TOKEN=…",
					MinHeight: t.Space.Px64, A11yName: locales.IntegEnvLabel()})
			}})
		ui.Row().Style(style.Gap(t.Space.Px6), style.Align(style.Center)).Children(func() {
			ui.Switch(f.Enabled, "").Label(locales.IntegEnable())
			comp.Text(comp.TextProps{Text: locales.IntegEnable(), Style: t.Text.Body, Color: t.Color.Fg.Default})
		})
		ui.Row().Style(style.Gap(t.Space.Px6), style.Align(style.Center)).Children(func() {
			ui.Switch(f.Trusted, "").Label(locales.IntegTrusted())
			comp.Text(comp.TextProps{Text: locales.IntegTrusted(), Style: t.Text.Body, Color: t.Color.Fg.Default})
		})
		ui.Row().Style(style.Gap(t.Space.Px6)).Children(func() {
			cancel := comp.Button(comp.ButtonProps{Label: locales.IntegCancel(), Variant: comp.Ghost})
			cancel.OnClick(func() {
				if m.OnMCPCancel != nil {
					m.OnMCPCancel()
				}
			})
			save := comp.Button(comp.ButtonProps{Label: locales.IntegSave(), Variant: comp.Primary})
			save.OnClick(func() {
				if m.OnMCPSave != nil {
					m.OnMCPSave(f.Values())
				}
			})
		})
	})
}

func (m *Model) AgentsPage() {
	m.ensure()
	t := theme.T()
	m.page(locales.IntegAgentsPageTitle(), locales.IntegAgentsPageDesc(),
		func() {
			btn := comp.Button(comp.ButtonProps{Label: locales.IntegRefresh(), Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM})
			btn.OnClick(func() {
				if m.OnRefresh != nil {
					m.OnRefresh()
				}
			})
		}, func() {
			pattern.SettingsSection(pattern.SettingsSectionProps{
				Title: locales.IntegAgentsSection(),
				Action: func() {
					ui.Dynamic(func() {
						comp.Text(comp.TextProps{
							Text:  locales.IntegAgentCount(fmt.Sprint(len(m.Agents.Get()))),
							Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
						})
					})
				},
				Build: func() {
					ui.Dynamic(func() { m.agentsBody() })
				},
			})
		})
}

func (m *Model) agentsBody() {
	agents := m.Agents.Get()
	if m.Loading.Get() && len(agents) == 0 {
		m.loading()
		return
	}
	if len(agents) == 0 {
		pattern.EmptyState(pattern.EmptyStateProps{
			Icon: icon.Cpu, Title: locales.IntegNoAgents(),
			Description: locales.IntegNoAgentsHint(),
		})
		return
	}
	for i, agent := range agents {
		if i > 0 {
			pattern.SettingsDivider()
		}
		m.agentRow(agent)
	}
}

func (m *Model) agentRow(agent Agent) {
	t := theme.T()
	selected := m.SelectedAgent
	name := agent.Name
	pattern.SettingsRow(pattern.SettingsRowProps{
		Title:       agent.Name,
		Description: agent.Description,
		Detail: func() {
			ui.Row().Style(style.Gap(t.Space.Px6), style.Align(style.Center), style.Wrap(true)).Children(func() {
				comp.Badge(comp.BadgeProps{Label: sourceLabel(agent.Source), Tone: comp.RoleAccent})
				if agent.ReadOnly {
					comp.Badge(comp.BadgeProps{Label: locales.IntegReadOnly(), Tone: comp.RoleNeutral})
				}
				if agent.Background {
					comp.Badge(comp.BadgeProps{Label: locales.IntegBackground(), Tone: comp.RoleInfo})
				}
				for _, tool := range agent.Tools {
					comp.Badge(comp.BadgeProps{Label: tool, Tone: comp.RoleNeutral})
				}
				for _, tool := range agent.Disallowed {
					comp.Badge(comp.BadgeProps{Label: locales.IntegDisallowedTool(tool), Tone: comp.RoleDanger})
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
					comp.Text(comp.TextProps{Text: strings.Join(facts, " · "), Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1})
				}
			})
		},
		Control: func() {
			// The button reads the selection, so its word follows the panel
			// this row shows.
			ui.Dynamic(func() {
				label := locales.IntegViewPrompt()
				if selected.Get() == name {
					label = locales.IntegCollapse()
				}
				btn := comp.Button(comp.ButtonProps{Label: label, Icon: icon.File, Variant: comp.Ghost, Size: comp.SizeSM})
				btn.OnClick(func() {
					if selected.Get() == name {
						selected.Set("")
					} else {
						selected.Set(name)
					}
				})
			})
		},
	})
	ui.Show(func() bool { return selected.Get() == name && agent.SystemPrompt != "" }, func() {
		pattern.SettingsDivider()
		ui.Column().Style(style.Padding(t.Space.Px8, pattern.SettingsRowPaddingX)).Children(func() {
			ui.Text(truncate(agent.SystemPrompt, 6000)).Style(style.Font("Consolas"), style.FontSize(t.Text.Code.Size), style.LineHeight(t.Text.Code.LineHeight), style.TextColor(t.Color.Fg.Default), style.Padding(t.Space.Px8), style.Background(t.Color.Bg.Sunken), style.Radius(t.Radius.Control)).Selectable()
		})
	})
}

func (m *Model) page(title, description string, action func(), body func()) {
	pattern.SettingsPage(pattern.SettingsPageProps{
		Title:       title,
		Description: description,
		Action:      action,
		Body: func() {
			m.banners()
			body()
		},
	})
}

func (m *Model) banners() {
	ui.Dynamic(func() {
		if message := m.Message.Get(); message != "" {
			pattern.Banner(pattern.BannerProps{Title: locales.IntegSavedBanner(), Text: message, Tone: comp.RoleSuccess, OnDismiss: m.OnDismiss})
		}
		if problem := m.Error.Get(); problem != "" {
			pattern.Banner(pattern.BannerProps{Title: locales.IntegCannotContinue(), Text: problem, Tone: comp.RoleDanger, OnDismiss: m.OnDismiss})
		}
	})
}

func (m *Model) loading() {
	t := theme.T()
	ui.Row().Style(style.Gap(t.Space.Px8), style.Align(style.Center)).Children(func() {
		comp.Spinner(comp.SpinnerProps{})
		comp.Text(comp.TextProps{Text: locales.IntegLoading(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	})
}

// filteredSkills reads both signals, so the list follows the query and the
// data without remounting the field.
func (m *Model) filteredSkills() []Skill {
	skills := m.Skills.Get()
	query := strings.ToLower(strings.TrimSpace(m.SkillQuery.Get()))
	if query == "" {
		return skills
	}
	out := make([]Skill, 0, len(skills))
	for _, skill := range skills {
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
