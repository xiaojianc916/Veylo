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

	"poietica/internal/ui/comp"
	"poietica/internal/ui/icon"
	"poietica/internal/ui/pattern"
	"poietica/internal/ui/theme"
)

// Sections are the settings page IDs this package renders.
func Sections() []string { return []string{"plugins", "skills", "mcp", "subagents"} }

// Handles reports whether section is an integrations page.
func Handles(section string) bool {
	for _, s := range Sections() {
		if s == section {
			return true
		}
	}
	return false
}

// Plugin is one installed or built-in plugin row.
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
}

// Skill is one discovered prompt skill.
type Skill struct {
	Name        string
	Description string
	Path        string
	Source      string
	Tools       []string
	Enabled     bool
	Content     string
}

// Agent is one subagent definition.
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

// MCPServer is one configured server with its live status.
type MCPServer struct {
	ID          string
	Name        string
	Command     string
	Args        []string
	Env         map[string]string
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
	Args    string
	Env     string
	Enabled bool
}

// Model is the integrations view state.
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

	OnPluginToggle    func(id string, enabled bool)
	OnPluginReload    func(id string)
	OnPluginReloadAll func()
	OnPluginOpenDir   func()
	OnPluginSettings  func(route string)
	OnSkillToggle     func(path string, enabled bool)
	OnMCPNew          func()
	OnMCPEdit         func(id string)
	OnMCPToggle       func(id string, enabled bool)
	OnMCPDelete       func(id string)
	OnMCPSave         func(form MCPForm)
	OnMCPCancel       func()
	OnRefresh         func()
	OnDismiss         func()
}

// PluginsPage renders installed and built-in plugins.
func (m *Model) PluginsPage(c *ui.Context) {
	m.page(c, "插件", "运行时插件从磁盘加载；官方插件编译进二进制。启用、重载和权限都在这里管理。",
		func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: "打开文件夹", Icon: icon.Folder, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnPluginOpenDir != nil {
				m.OnPluginOpenDir()
			}
			if btn := comp.Button(c, comp.ButtonProps{Label: "全部重载", Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnPluginReloadAll != nil {
				m.OnPluginReloadAll()
			}
		}, func() {
			if m.Loading && len(m.Plugins) == 0 {
				m.loading(c)
				return
			}
			official, runtime := splitPlugins(m.Plugins)
			if len(official) > 0 {
				pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: "官方内置", Build: func() {
					for i, plugin := range official {
						plugin := plugin
						if i > 0 {
							pattern.SettingsDivider(c)
						}
						m.pluginRow(c, plugin)
					}
				}})
			}
			pattern.SettingsSection(c, pattern.SettingsSectionProps{Title: "运行时插件", Build: func() {
				if len(runtime) == 0 {
					pattern.EmptyState(c, pattern.EmptyStateProps{
						Icon: icon.Plugins, Title: "未安装插件",
						Description: "把插件文件夹放进插件目录，然后重载。",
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
		})
}

func (m *Model) pluginRow(c *ui.Context, plugin Plugin) {
	t := theme.T(c)
	control := func() {
		if plugin.Official {
			settings := plugin.Settings
			btn := comp.Button(c, comp.ButtonProps{Label: "设置", Icon: icon.Settings, Variant: comp.Secondary, Size: comp.SizeSM})
			if btn.Clicked() && m.OnPluginSettings != nil {
				m.OnPluginSettings(settings)
			}
			return
		}
		on := plugin.Enabled
		sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: "启用 " + plugin.Name})
		if sw.Changed() && m.OnPluginToggle != nil {
			m.OnPluginToggle(plugin.ID, on)
		}
		btn := comp.Button(c, comp.ButtonProps{Label: "重载", Icon: icon.Refresh, Variant: comp.Ghost, Size: comp.SizeSM})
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
					comp.Badge(c, comp.BadgeProps{Label: "官方内置", Tone: comp.RoleSuccess})
				}
				if !plugin.Loaded && plugin.Enabled && !plugin.Official {
					comp.Badge(c, comp.BadgeProps{Label: "加载失败", Tone: comp.RoleDanger})
				}
				for _, permission := range plugin.Permissions {
					comp.Badge(c, comp.BadgeProps{Label: permission, Tone: comp.RoleNeutral})
				}
				comp.Text(c, comp.TextProps{
					Text:  fmt.Sprintf("%d 个工具 · %d 个命令 · %d 个面板", plugin.Tools, plugin.Commands, plugin.Panels),
					Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
				})
			})
			if plugin.Dir != "" {
				comp.Text(c, comp.TextProps{Text: plugin.Dir, Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1})
			}
			if plugin.Error != "" {
				comp.Text(c, comp.TextProps{Text: plugin.Error, Style: t.Text.Code, Color: t.Color.Danger.Fg, MaxLines: 6, Selectable: true})
			}
		},
		Control: control,
	})
}

// SkillsPage renders discovered prompt skills.
func (m *Model) SkillsPage(c *ui.Context) {
	m.page(c, "技能", "技能是 SKILL.md 提示词包。对话只注入名称和说明，需要时再加载正文。",
		func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: "刷新", Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnRefresh != nil {
				m.OnRefresh()
			}
		}, func() {
			t := theme.T(c)
			pattern.SettingsSection(c, pattern.SettingsSectionProps{
				Title: "技能",
				Action: func() {
					comp.Text(c, comp.TextProps{Text: fmt.Sprintf("%d 个技能", len(m.filteredSkills())), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				},
				Build: func() {
					comp.Input(c, comp.InputProps{Value: &m.SkillQuery, Placeholder: "搜索名称、说明或路径", A11yName: "搜索技能"}).WidthPercent(100)
					if m.Loading && len(m.Skills) == 0 {
						m.loading(c)
						return
					}
					skills := m.filteredSkills()
					if len(skills) == 0 {
						pattern.EmptyState(c, pattern.EmptyStateProps{
							Icon: icon.Package, Title: "没有匹配的技能",
							Description: "把 SKILL.md 文件夹放进用户技能目录或工作区的 .poietica/skills。",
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
	label := "查看"
	if m.SelectedSkill == skill.Path {
		label = "收起"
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
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: "启用技能 " + skill.Name})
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
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: "启用技能 " + skill.Name})
			if sw.Changed() && m.OnSkillToggle != nil {
				m.OnSkillToggle(skill.Path, on)
			}
			label := "查看"
			if m.SelectedSkill == skill.Path {
				label = "收起"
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

// MCPPage renders configured MCP servers and the editor.
func (m *Model) MCPPage(c *ui.Context) {
	m.page(c, "MCP", "MCP 服务器把外部工具接入同一个权限与审批管线；名称会出现在 mcp__<server>__<tool> 里。",
		func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: "添加服务器", Icon: icon.Plus, Variant: comp.Primary, Size: comp.SizeSM}); btn.Clicked() && m.OnMCPNew != nil {
				m.OnMCPNew()
			}
		}, func() {
			t := theme.T(c)
			if m.MCPFormOpen {
				pattern.SettingsSection(c, pattern.SettingsSectionProps{Build: func() { m.mcpForm(c) }})
			}
			pattern.SettingsSection(c, pattern.SettingsSectionProps{
				Title: "服务器",
				Action: func() {
					comp.Text(c, comp.TextProps{Text: fmt.Sprintf("%d 个服务器", len(m.Servers)), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				},
				Build: func() {
					if m.Loading && len(m.Servers) == 0 {
						m.loading(c)
						return
					}
					if len(m.Servers) == 0 {
						pattern.EmptyState(c, pattern.EmptyStateProps{
							Icon: icon.Plug, Title: "还没有 MCP 服务器",
							Description: "添加一个 stdio 服务器；工具会在下次启动时连接。",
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
						Text: "环境变量 " + strings.Join(keys, ", "), Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1,
					})
				}
			})
		},
		Control: func() {
			on := server.Enabled
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: "启用服务器 " + server.Name})
			if sw.Changed() && m.OnMCPToggle != nil {
				m.OnMCPToggle(server.ID, on)
			}
			edit := comp.Button(c, comp.ButtonProps{Label: "编辑", Icon: icon.Pencil, Variant: comp.Ghost, Size: comp.SizeSM})
			if edit.Clicked() && m.OnMCPEdit != nil {
				m.OnMCPEdit(server.ID)
			}
			del := comp.Button(c, comp.ButtonProps{Label: "删除", Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM})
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
			sw := comp.Switch(c, comp.SwitchProps{On: &on, A11yName: "启用服务器 " + server.Name})
			if sw.Changed() && m.OnMCPToggle != nil {
				m.OnMCPToggle(server.ID, on)
			}
			edit := comp.Button(c, comp.ButtonProps{Label: "编辑", Icon: icon.Pencil, Variant: comp.Ghost, Size: comp.SizeSM})
			if edit.Clicked() && m.OnMCPEdit != nil {
				m.OnMCPEdit(server.ID)
			}
			del := comp.Button(c, comp.ButtonProps{Label: "删除", Icon: icon.Trash, Variant: comp.Ghost, Size: comp.SizeSM})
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
			comp.Text(c, comp.TextProps{Text: "环境变量 " + strings.Join(keys, ", "),
				Style: t.Text.Caption, Color: t.Color.Fg.Subtle, MaxLines: 1})
		}
	}})
}

func (m *Model) mcpForm(c *ui.Context) {
	t := theme.T(c)
	ui.Column(c).Padding(t.Space.Px16).Gap(t.Space.Px12).Children(func() {
		title := "添加 MCP 服务器"
		if m.MCPForm.ID != "" {
			title = "编辑 MCP 服务器"
		}
		comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Title, Color: t.Color.Fg.Default})
		pattern.FormField(c, pattern.FormFieldProps{Label: "名称", Required: true,
			Help: "小写字母、数字和连字符，最多 24 个字符。",
			Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.MCPForm.Name, Placeholder: "github", A11yName: "服务器名称"})
			}})
		pattern.FormField(c, pattern.FormFieldProps{Label: "命令", Required: true,
			Build: func() {
				comp.Input(c, comp.InputProps{Value: &m.MCPForm.Command, Placeholder: "npx", A11yName: "启动命令"})
			}})
		pattern.FormField(c, pattern.FormFieldProps{Label: "参数", Help: "每行一个参数。",
			Build: func() {
				comp.TextArea(c, comp.TextAreaProps{Value: &m.MCPForm.Args, Placeholder: "-y\n@modelcontextprotocol/server-github",
					MinHeight: t.Space.Px64, A11yName: "参数"})
			}})
		pattern.FormField(c, pattern.FormFieldProps{Label: "环境变量", Help: "每行一个 KEY=VALUE。",
			Build: func() {
				comp.TextArea(c, comp.TextAreaProps{Value: &m.MCPForm.Env, Placeholder: "GITHUB_TOKEN=…",
					MinHeight: t.Space.Px64, A11yName: "环境变量"})
			}})
		ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Children(func() {
			comp.Switch(c, comp.SwitchProps{On: &m.MCPForm.Enabled, A11yName: "启用服务器"})
			comp.Text(c, comp.TextProps{Text: "启用", Style: t.Text.Body, Color: t.Color.Fg.Default})
		})
		ui.Row(c).Gap(t.Space.Px6).Children(func() {
			cancel := comp.Button(c, comp.ButtonProps{Label: "取消", Variant: comp.Ghost})
			if cancel.Clicked() && m.OnMCPCancel != nil {
				m.OnMCPCancel()
			}
			save := comp.Button(c, comp.ButtonProps{Label: "保存", Variant: comp.Primary})
			if save.Clicked() && m.OnMCPSave != nil {
				m.OnMCPSave(m.MCPForm)
			}
		})
	})
}

// AgentsPage renders subagent definitions.
func (m *Model) AgentsPage(c *ui.Context) {
	m.page(c, "子代理", "主代理和子代理使用同一种定义：内置、用户目录和工作区的 .poietica/agents。",
		func() {
			if btn := comp.Button(c, comp.ButtonProps{Label: "刷新", Icon: icon.Refresh, Variant: comp.Secondary, Size: comp.SizeSM}); btn.Clicked() && m.OnRefresh != nil {
				m.OnRefresh()
			}
		}, func() {
			t := theme.T(c)
			pattern.SettingsSection(c, pattern.SettingsSectionProps{
				Title: "子代理",
				Action: func() {
					comp.Text(c, comp.TextProps{Text: fmt.Sprintf("%d 个子代理", len(m.Agents)), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
				},
				Build: func() {
					if m.Loading && len(m.Agents) == 0 {
						m.loading(c)
						return
					}
					if len(m.Agents) == 0 {
						pattern.EmptyState(c, pattern.EmptyStateProps{
							Icon: icon.Cpu, Title: "没有子代理",
							Description: "把 Markdown 定义放进 .poietica/agents 后刷新。",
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
	label := "查看提示词"
	if m.SelectedAgent == agent.Name {
		label = "收起"
	}
	pattern.SettingsRow(c, pattern.SettingsRowProps{
		Title:       agent.Name,
		Description: agent.Description,
		Detail: func() {
			ui.Row(c).Gap(t.Space.Px6).AlignItems(ui.Center).Wrap().Children(func() {
				comp.Badge(c, comp.BadgeProps{Label: sourceLabel(agent.Source), Tone: comp.RoleAccent})
				if agent.ReadOnly {
					comp.Badge(c, comp.BadgeProps{Label: "只读", Tone: comp.RoleNeutral})
				}
				if agent.Background {
					comp.Badge(c, comp.BadgeProps{Label: "后台", Tone: comp.RoleInfo})
				}
				for _, tool := range agent.Tools {
					comp.Badge(c, comp.BadgeProps{Label: tool, Tone: comp.RoleNeutral})
				}
				for _, tool := range agent.Disallowed {
					comp.Badge(c, comp.BadgeProps{Label: "禁用 " + tool, Tone: comp.RoleDanger})
				}
				facts := []string{}
				if agent.Model != "" {
					facts = append(facts, "模型 "+agent.Model)
				}
				if agent.Mode != "" {
					facts = append(facts, "模式 "+agent.Mode)
				}
				if agent.MaxSteps > 0 {
					facts = append(facts, fmt.Sprintf("最多 %d 步", agent.MaxSteps))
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
						comp.Badge(c, comp.BadgeProps{Label: "只读", Tone: comp.RoleNeutral})
					}
					if agent.Background {
						comp.Badge(c, comp.BadgeProps{Label: "后台", Tone: comp.RoleInfo})
					}
				})
				if agent.Description != "" {
					comp.Text(c, comp.TextProps{Text: agent.Description, Style: t.Text.Caption,
						Color: t.Color.Fg.Muted, MaxLines: 2})
				}
			})
			label := "查看提示词"
			if m.SelectedAgent == agent.Name {
				label = "收起"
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
			facts = append(facts, "模型 "+agent.Model)
		}
		if agent.Mode != "" {
			facts = append(facts, "模式 "+agent.Mode)
		}
		if agent.MaxSteps > 0 {
			facts = append(facts, fmt.Sprintf("最多 %d 步", agent.MaxSteps))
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
					comp.Badge(c, comp.BadgeProps{Label: "禁用 " + tool, Tone: comp.RoleDanger})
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

// page draws the shared header, scroll area and banners. It is the one settings
// frame, so a plugin card, a skill card and an MCP row all sit in the same
// centered column.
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
		pattern.Banner(c, pattern.BannerProps{Title: "已保存", Text: m.Message, Tone: comp.RoleSuccess, OnDismiss: m.OnDismiss})
	}
	if m.Error != "" {
		pattern.Banner(c, pattern.BannerProps{Title: "无法继续", Text: m.Error, Tone: comp.RoleDanger, OnDismiss: m.OnDismiss})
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
		comp.Text(c, comp.TextProps{Text: "正在读取…", Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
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
	switch {
	case !server.Enabled:
		return "已停用", comp.RoleNeutral
	case server.StatusError != "":
		return "连接失败", comp.RoleDanger
	case server.Connected:
		if server.Tools > 0 {
			return fmt.Sprintf("已连接 · %d 个工具", server.Tools), comp.RoleSuccess
		}
		return "已连接", comp.RoleSuccess
	default:
		return "未连接", comp.RoleNeutral
	}
}

func sourceLabel(source string) string {
	switch source {
	case "user":
		return "用户"
	case "workspace":
		return "工作区"
	case "built-in":
		return "内置"
	}
	if source == "" {
		return "内置"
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
