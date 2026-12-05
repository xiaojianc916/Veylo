package app

import (
	"fmt"
	"os"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"poietica/internal/domain"
)

type settingsSection struct {
	id, title, icon string
}

var settingsGroups = [][]settingsSection{
	{
		{"general", "通用", "settings"},
		{"appearance", "外观", "sparkles"},
	},
	{
		{"providers", "模型", "sparkles"},
		{"roles", "模型角色", "cpu"},
		{"agent", "智能体", "terminal"},
		{"memory", "记忆", "brain"},
		{"persona", "个性化", "wand"},
		{"plugins", "插件", "plugins"},
		{"skills", "技能", "package"},
		{"mcp", "MCP", "plug"},
		{"capabilities", "电脑控制", "monitor"},
		{"proxy", "反向代理", "component"},
	},
	{
		{"usage", "用量", "chart"},
		{"archived", "已归档", "archive"},
		{"grants", "授权管理", "shield-check"},
		{"storage", "存储", "folder"},
		{"about", "关于", "message"},
	},
}

// settingsSidebar is the settings-mode navigation, matching Poietica's
// settings-navigation geometry: 32 DIP rows, 8 DIP inset, grouped sections.
func (a *App) settingsSidebar(c *ui.Context, p *palette) {
	section := strings.Split(strings.TrimPrefix(a.router.Path(), "/settings/"), "/")[0]
	ui.Column(c).Width(280).FillHeight().Background(p.Chrome).Children(func() {
		ui.Row(c).Padding(8).Children(func() {
			back := ui.ButtonBase(c).Height(32).FillWidth().Radius(10).Padding(0, 8).Gap(8).
				AlignItems(ui.Center).Label("返回")
			if back.Hovered() {
				back.Background(p.SidebarAccent)
			}
			back.Children(func() {
				ui.Icon(c, icon("arrow")).FontSize(16).TextColor(p.TextMuted)
				ui.Text(c, "返回").FontSize(12).TextColor(p.TextMuted).Grow(1)
			})
			back.OnClick(func() { a.router.Push("/") })
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(8, 8, 16, 8).Gap(14).Children(func() {
				for _, group := range settingsGroups {
					ui.Column(c).Gap(1).Children(func() {
						for _, item := range group {
							item := item
							a.pNavRow(c, item.title, item.icon, section == item.id, func() {
								a.router.Push("/settings/" + item.id)
							})
						}
					})
				}
			})
		})
		ui.Row(c).Padding(8, 8, 12, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			a.pIconButton(c, "help", "帮助与关于", 28,
				section == "about", func() { a.router.Push("/settings/about") })
			a.pIconButton(c, "settings", "设置", 28, true, func() {
				a.router.Push("/settings/general")
			})
		})
	})
}

// settingsPage is the 720 DIP centered settings column.
func (a *App) settingsPage(c *ui.Context, title string, body func()) {
	p := a.style(c)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(720).Margin(0, ui.Auto).
			Padding(28, 32, 56, 32).Gap(24).Children(func() {
			ui.Text(c, title).FontSize(19).FontWeight(640).TextColor(p.Text)
			body()
		})
	})
}

type settingsRowSpec struct {
	label   string
	desc    string
	control func()
}

// settingsGroup is one titled surface of rows, as Poietica's SettingsGroup.
func (a *App) settingsGroup(c *ui.Context, title string, rows ...settingsRowSpec) {
	p := a.style(c)
	ui.Column(c).Gap(8).Children(func() {
		if title != "" {
			ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(p.TextMuted).
				Padding(0, 2)
		}
		surface := ui.Column(c).Background(p.Card).Radius(10).
			Border(1, p.CardBorder).Clip()
		surface.Children(func() {
			for i, row := range rows {
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(settingsDivider(p)).Margin(0, 14)
				}
				row := row
				ui.Row(c).Padding(11, 14).Gap(16).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, row.label).FontSize(13).FontWeight(500).TextColor(p.Text)
						if row.desc != "" {
							ui.Text(c, row.desc).FontSize(11).TextColor(p.TextMuted)
						}
					})
					if row.control != nil {
						row.control()
					}
				})
			}
		})
	})
}

func settingsDivider(p *palette) ui.Color {
	if p.Dark {
		return ui.Hex("#353535")
	}
	return p.CardBorder
}

func (a *App) settings(c *ui.Context, section string) {
	section = strings.Split(section, "/")[0]
	switch section {
	case "providers":
		a.providersPage(c)
	case "agent":
		a.agentPage(c)
	case "plugins":
		a.settingsPage(c, "插件", func() { a.pluginsBody(c) })
	case "usage":
		a.settingsPage(c, "用量", func() {
			ui.Text(c, "记录在本机最近 30 天的 token 用量").FontSize(12).TextColor(a.style(c).TextMuted)
			a.usageBody(c)
		})
	case "archived":
		a.archivedPage(c)
	case "grants":
		a.grantsPage(c)
	case "storage":
		a.storagePage(c)
	case "roles":
		a.modelRolesPage(c)
	case "memory":
		a.memoryPage(c)
	case "persona":
		a.personaPage(c)
	case "skills":
		a.skillsPage(c)
	case "mcp":
		a.mcpPage(c)
	case "capabilities":
		a.capabilitiesPage(c)
	case "proxy":
		a.workbuddyPage(c)
	case "about":
		a.aboutPage(c)
	case "appearance":
		a.appearancePage(c)
	default:
		a.generalPage(c)
	}
}

func (a *App) generalPage(c *ui.Context) {
	p := a.style(c)
	a.settingsPage(c, "通用", func() {
		a.settingsGroup(c, "对话",
			settingsRowSpec{
				label: "用修饰键发送",
				desc:  "开启后 Enter 换行，Ctrl / ⌘ + Enter 发送；关闭时相反",
				control: func() {
					a.switchSetting(c, "composer.modifier_send", false, "用修饰键发送")
				},
			},
			settingsRowSpec{
				label: "完成时通知",
				desc:  "长任务结束时发一条系统通知；窗口在前台时只留屏幕上那一条",
				control: func() {
					a.switchSetting(c, "notify.on_complete", true, "完成时通知")
				},
			},
		)
		a.settingsGroup(c, "安全",
			settingsRowSpec{
				label: "删除前确认",
				desc:  "删除对话前再确认一次",
				control: func() {
					a.switchSetting(c, "confirm.delete", true, "删除前确认")
				},
			},
		)
		a.settingsGroup(c, "模型",
			settingsRowSpec{
				label: "默认模型",
				desc:  "新对话使用的模型",
				control: func() {
					name := a.activeProfile.Name
					if name == "" {
						name = "未配置"
					}
					a.pMenuChip(c, name, func(m *ui.Menu) {
						for _, profile := range a.profiles {
							profile := profile
							if m.Item(profile.Name).Radio(profile.ID == a.activeProfile.ID).Chosen() {
								_ = a.store.SetActiveProfile(profile.ID)
								a.ReloadProfiles()
							}
						}
					}).Width(190)
				},
			},
			settingsRowSpec{
				label: "按用途指定",
				desc:  "为快速任务、深度思考、子任务等单独选择模型",
				control: func() {
					ui.Icon(c, icon("chevron")).FontSize(14).TextColor(p.TextSubtle)
				},
			},
		)
		a.settingsGroup(c, "运行时",
			settingsRowSpec{
				label: "Agent 运行时",
				desc: fmt.Sprintf("Go query loop · 上下文预算 %s tokens · 工具超时 %ss",
					humanInt(a.settingInt(agentSettingContextBudget, 96000)),
					strconv.Itoa(a.settingInt(agentSettingToolTimeout, 120))),
				control: func() {
					pButton(c, "Agent 设置", "", buttonSecondary, func() {
						a.router.Push("/settings/agent")
					})
				},
			},
		)
		a.settingsGroup(c, "重置",
			settingsRowSpec{
				label: "恢复默认设置",
				desc:  "把全部设置项还原为初始值；对话、模型与插件不受影响",
				control: func() {
					pButton(c, "恢复默认", "", buttonSecondary, a.resetSettings)
				},
			},
		)
	})
}

func (a *App) appearancePage(c *ui.Context) {
	p := a.style(c)
	resolved := "浅色"
	if p.Dark {
		resolved = "深色"
	}
	a.settingsPage(c, "外观", func() {
		a.settingsGroup(c, "主题",
			settingsRowSpec{label: "颜色模式", desc: "浅色、深色或跟随系统；当前显示为" + resolved, control: func() {
				a.themePicker(c)
			}},
			settingsRowSpec{label: "强调色", desc: "跟随系统强调色", control: func() {
				pBadge(c, "系统", p.TextMuted)
			}},
		)
		a.settingsGroup(c, "界面",
			settingsRowSpec{label: "语言", desc: "界面语言", control: func() {
				pBadge(c, "简体中文", p.TextMuted)
			}},
			settingsRowSpec{label: "减少动态效果", desc: "跟随系统辅助功能设置", control: func() {
				pBadge(c, "系统", p.TextMuted)
			}},
		)
	})
}

// themePicker is the color-mode select: system, light, or dark. The choice
// is persisted and applied through MyGo's ThemeModule, so the whole window
// follows it without a restart.
func (a *App) themePicker(c *ui.Context) {
	value, _ := a.store.GetSetting("appearance.theme")
	label := map[string]string{"light": "浅色", "dark": "深色", "system": "跟随系统"}[value]
	if label == "" {
		label = "跟随系统"
	}
	a.pMenuChip(c, label, func(m *ui.Menu) {
		for _, option := range []struct{ value, label string }{
			{"light", "浅色"},
			{"dark", "深色"},
			{"system", "跟随系统"},
		} {
			option := option
			if m.Item(option.label).Radio(value == option.value).Chosen() {
				_ = a.store.SetSetting("appearance.theme", option.value)
				a.applyTheme()
				a.invalidate()
			}
		}
	}).Width(190)
}

// applyTheme resolves appearance.theme and hands it to MyGo. It is safe
// before App.Run.
func (a *App) applyTheme() {
	value, _ := a.store.GetSetting("appearance.theme")
	source := mygo.ThemeSystem
	switch value {
	case "light":
		source = mygo.ThemeLight
	case "dark":
		source = mygo.ThemeDark
	}
	mygo.Theme.SetSource(source)
}

func (a *App) providersPage(c *ui.Context) {
	p := a.style(c)
	a.ensureProfileForm()
	a.settingsPage(c, "模型", func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "已配置的模型").FontSize(11).FontWeight(600).TextColor(p.TextMuted).Grow(1)
			pButton(c, "添加模型", "plus", buttonSecondary, a.newProfileForm)
		})
		ui.Column(c).Background(p.Card).Radius(10).Border(1, p.CardBorder).Children(func() {
			for i, profile := range a.profiles {
				profile := profile
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(settingsDivider(p)).Margin(0, 14)
				}
				ui.Row(c).Padding(11, 14).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, profile.Name).FontSize(13).FontWeight(500).TextColor(p.Text)
							if profile.ID == a.activeProfile.ID {
								pBadge(c, "默认", p.Success)
							}
						})
						ui.Text(c, fmt.Sprintf("%s · %s", profile.Kind.Label(), profile.Model)).
							FontSize(11).TextColor(p.TextMuted).SingleLine()
					})
					if profile.ID != a.activeProfile.ID {
						pButton(c, "设为默认", "", buttonGhost, func() {
							_ = a.store.SetActiveProfile(profile.ID)
							a.ReloadProfiles()
						})
					}
					pButton(c, "编辑", "", buttonSecondary, func() { a.loadProfileForm(profile) })
					a.pIconButton(c, "trash", "删除模型", 28, false, func() {
						a.profileDeleteID = profile.ID
						a.profileDeleteOpen = true
					})
				})
			}
		})

		a.settingsGroup(c, "模型设置",
			settingsRowSpec{label: "名称", desc: "显示在模型选择器里", control: func() {
				a.pInput(c, &a.profileName, "我的模型", "名称").Width(300)
			}},
			settingsRowSpec{label: "类型", desc: "OpenAI-compatible / Anthropic / 离线演示", control: func() {
				kindLabel := []string{"OpenAI-compatible", "Anthropic", "离线演示"}[a.profileKind]
				a.pMenuChip(c, kindLabel, func(m *ui.Menu) {
					if m.Item("OpenAI-compatible").Radio(a.profileKind == 0).Chosen() {
						a.setProfileKind(0)
					}
					if m.Item("Anthropic").Radio(a.profileKind == 1).Chosen() {
						a.setProfileKind(1)
					}
					if m.Item("离线演示").Radio(a.profileKind == 2).Chosen() {
						a.setProfileKind(2)
					}
				}).Width(190)
			}},
			settingsRowSpec{label: "Base URL", desc: "兼容接口的根地址", control: func() {
				a.pInput(c, &a.profileBaseURL, "https://api.openai.com/v1", "Base URL").Width(300)
			}},
			settingsRowSpec{label: "模型", desc: "请求时使用的模型 id", control: func() {
				a.pInput(c, &a.profileModel, "gpt-4.1-mini", "模型").Width(300)
			}},
			settingsRowSpec{label: "API Key", desc: "只保存在本机 SQLite", control: func() {
				key := ui.TextInputBase(c, &a.profileAPIKey).Height(32).Width(300).Radius(8).
					Padding(0, 10).FontSize(13).Password().Placeholder("sk-…").Label("API Key").
					Background(p.Input).Border(1, p.InputBorder)
				_ = key
			}},
			settingsRowSpec{label: "最大输出", desc: "tokens", control: func() {
				ui.NumberInput(c, &a.profileMaxTokens, 256, 200000, 256).
					Height(32).Width(140).Radius(8).Background(p.Input).Border(1, p.InputBorder)
			}},
			settingsRowSpec{label: "温度", desc: "0 到 2", control: func() {
				ui.NumberInput(c, &a.profileTemperature, 0, 2, 0.1).
					Height(32).Width(140).Radius(8).Background(p.Input).Border(1, p.InputBorder)
			}},
		)
		if a.profileError != "" {
			ui.Text(c, a.profileError).FontSize(12).TextColor(p.Danger)
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.Spacer(c)
			pButton(c, "重置", "", buttonGhost, func() {
				a.profileFormID = ""
				a.newProfileForm()
			})
			pButton(c, "保存模型", "", buttonPrimary, a.saveProfileForm)
		})
	})
}

func (a *App) setProfileKind(i int) {
	a.profileKind = i
	if strings.TrimSpace(a.profileBaseURL) == "" {
		a.profileBaseURL = kindFromIndex(i).DefaultBaseURL()
	}
	if strings.TrimSpace(a.profileModel) == "" {
		a.profileModel = kindFromIndex(i).DefaultModel()
	}
}

func (a *App) agentPage(c *ui.Context) {
	p := a.style(c)
	a.loadAgentForm()
	a.settingsPage(c, "Agent", func() {
		a.settingsGroup(c, "循环与上下文",
			settingsRowSpec{label: "安全轮次上限", desc: "0 表示不限制；循环以最终答复、取消或工具决策结束", control: func() {
				ui.NumberInput(c, &a.agentMaxSteps, 0, 500, 1).
					Height(32).Width(140).Radius(8).Background(p.Input).Border(1, p.InputBorder)
			}},
			settingsRowSpec{label: "上下文预算", desc: "超过后旧工具输出会被压缩", control: func() {
				ui.NumberInput(c, &a.agentContextBudget, 8000, 500000, 1000).
					Height(32).Width(160).Radius(8).Background(p.Input).Border(1, p.InputBorder)
			}},
			settingsRowSpec{label: "工具超时", desc: "单次工具调用的秒数上限", control: func() {
				ui.NumberInput(c, &a.agentToolTimeout, 10, 600, 10).
					Height(32).Width(140).Radius(8).Background(p.Input).Border(1, p.InputBorder)
			}},
			settingsRowSpec{label: "最大输出 tokens", desc: "0 表示使用模型配置", control: func() {
				ui.NumberInput(c, &a.agentMaxTokens, 0, 200000, 256).
					Height(32).Width(160).Radius(8).Background(p.Input).Border(1, p.InputBorder)
			}},
		)
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, "系统提示词追加").FontSize(11).FontWeight(600).TextColor(p.TextMuted).Padding(0, 2)
			a.pTextArea(c, &a.agentSystemPrompt, 5, 12,
				"追加到每个系统提示词末尾的额外指令…", "系统提示词追加")
		})
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			pButton(c, "保存 Agent 设置", "", buttonPrimary, a.saveAgentForm)
		})
		a.settingsGroup(c, "工具",
			settingsRowSpec{label: "已注册工具", desc: "工具声明只读、副作用与风险，由权限服务判定 allow / ask / deny", control: func() {
				pBadge(c, fmt.Sprintf("%d", len(a.registry.List())), p.TextMuted)
			}},
		)
		ui.Column(c).Background(p.Card).Radius(10).Border(1, p.CardBorder).Children(func() {
			for i, tool := range a.registry.List() {
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(settingsDivider(p)).Margin(0, 14)
				}
				ui.Row(c).Padding(8, 14).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tool.Name).Font("Consolas").FontSize(12).TextColor(p.Text).Width(170).SingleLine()
					pBadge(c, string(tool.Safety), p.TextMuted)
					ui.Text(c, tool.SideEffect).FontSize(11).TextColor(p.TextMuted).Width(80)
					ui.Text(c, tool.Risk).FontSize(11).TextColor(p.TextMuted).Width(60)
					ui.Text(c, tool.Source).FontSize(10).TextColor(p.TextSubtle).Grow(1).TextAlign(ui.End)
				})
			}
		})
	})
}

func (a *App) archivedPage(c *ui.Context) {
	p := a.style(c)
	a.settingsPage(c, "已归档", func() {
		var archived []domain.Thread
		for _, thread := range a.threads {
			if thread.Archived {
				archived = append(archived, thread)
			}
		}
		if len(archived) == 0 {
			a.pCard(c, 16, func() {
				ui.Text(c, "没有已归档的对话").FontSize(14).FontWeight(500).TextColor(p.Text)
				ui.Text(c, "在侧栏的对话菜单里选择「归档」，它就会出现在这里。").
					FontSize(12).TextColor(p.TextMuted)
			})
			return
		}
		ui.Column(c).Background(p.Card).Radius(10).Border(1, p.CardBorder).Children(func() {
			for i, thread := range archived {
				thread := thread
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(settingsDivider(p)).Margin(0, 14)
				}
				ui.Row(c).Padding(11, 14).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, thread.Title).FontSize(13).FontWeight(500).TextColor(p.Text).SingleLine()
						detail := relativeTime(thread.UpdatedAt)
						if thread.Workspace != "" {
							detail = shortPath(thread.Workspace) + " · " + detail
						}
						ui.Text(c, detail).FontSize(11).TextColor(p.TextMuted).SingleLine()
					})
					pButton(c, "打开", "", buttonGhost, func() { a.OpenThread(thread.ID, true) })
					pButton(c, "恢复", "", buttonSecondary, func() {
						a.SetThreadArchived(thread.ID, false)
					})
					a.pIconButton(c, "trash", "删除对话", 28, false, func() {
						a.requestAction("delete", thread.ID, 0)
					})
				})
			}
		})
	})
}

func (a *App) grantsPage(c *ui.Context) {
	p := a.style(c)
	if !a.grantsLoaded {
		a.grants, _ = a.store.RecentApprovals(100)
		a.grantsLoaded = true
	}
	a.settingsPage(c, "授权管理", func() {
		a.settingsGroup(c, "策略",
			settingsRowSpec{
				label: "权限来自工具契约",
				desc:  "每个工具声明只读、副作用、风险与是否总是询问；批准方式只决定哪些声明需要人工确认",
				control: func() {
					pBadge(c, "allow / ask / deny", p.TextMuted)
				},
			},
			settingsRowSpec{
				label: "批准记录",
				desc:  "最近 100 次允许、拒绝与过期的工具调用",
				control: func() {
					pButton(c, "刷新", "refresh", buttonGhost, func() {
						a.grants, _ = a.store.RecentApprovals(100)
						a.grantsLoaded = true
					})
				},
			},
		)
		if len(a.grants) == 0 {
			a.pCard(c, 16, func() {
				ui.Text(c, "还没有授权记录").FontSize(14).FontWeight(500).TextColor(p.Text)
				ui.Text(c, "当 agent 请求一个需要确认的工具时，决定会记录在这里。").
					FontSize(12).TextColor(p.TextMuted)
			})
			return
		}
		ui.Column(c).Background(p.Card).Radius(10).Border(1, p.CardBorder).Children(func() {
			for i, approval := range a.grants {
				approval := approval
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(settingsDivider(p)).Margin(0, 14)
				}
				ui.Row(c).Padding(9, 14).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(1).Children(func() {
						ui.Text(c, approval.ToolName).Font("Consolas").FontSize(12).TextColor(p.Text)
						ui.Text(c, shortPath(approval.Arguments)).FontSize(10).
							TextColor(p.TextSubtle).SingleLine()
					})
					pBadge(c, string(approval.Safety), p.TextMuted)
					statusColor := p.TextMuted
					switch approval.Status {
					case domain.ApprovalApproved:
						statusColor = p.Success
					case domain.ApprovalDenied:
						statusColor = p.Danger
					case domain.ApprovalPending:
						statusColor = p.Warning
					}
					ui.Text(c, string(approval.Status)).FontSize(11).TextColor(statusColor).Width(64)
					ui.Text(c, relativeTime(approval.CreatedAt)).FontSize(10).
						TextColor(p.TextSubtle).Width(54).TextAlign(ui.End)
				})
			}
		})
	})
}

func (a *App) storagePage(c *ui.Context) {
	p := a.style(c)
	var dbSize int64
	if info, err := os.Stat(a.paths.Database); err == nil {
		dbSize = info.Size()
	}
	a.settingsPage(c, "存储", func() {
		a.settingsGroup(c, "本机数据",
			settingsRowSpec{
				label: "数据库",
				desc:  shortPath(a.paths.Database),
				control: func() {
					pBadge(c, humanBytes(dbSize), p.TextMuted)
				},
			},
			settingsRowSpec{
				label: "数据目录",
				desc:  shortPath(a.paths.Dir),
				control: func() {
					pButton(c, "打开", "folder", buttonGhost, a.OpenDataFolder)
				},
			},
			settingsRowSpec{
				label: "插件目录",
				desc:  shortPath(a.paths.Plugins),
				control: func() {
					pButton(c, "打开", "folder", buttonGhost, a.OpenPluginsFolder)
				},
			},
			settingsRowSpec{
				label: "工具输出归档",
				desc:  "超过上限的工具结果落成文件，模型只拿到预览",
				control: func() {
					pButton(c, "查看", "folder", buttonGhost, func() {
						_ = mygo.Shell.OpenPath(a.paths.Artifacts)
					})
				},
			},
		)
		a.settingsGroup(c, "说明",
			settingsRowSpec{
				label:   "全部数据都在本机",
				desc:    "对话、消息、运行、授权、用量、设置与插件状态都写入同一个 SQLite 文件；没有远端账户",
				control: nil,
			},
		)
	})
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for value := n / unit; value >= unit; value /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func (a *App) aboutPage(c *ui.Context) {
	p := a.style(c)
	a.settingsPage(c, "关于", func() {
		a.settingsGroup(c, "版本",
			settingsRowSpec{label: "Poietica", desc: "原生 Go 重写 · MyGo Native UI · 单进程", control: func() {
				pBadge(c, a.opts.Version, p.TextMuted)
			}},
			settingsRowSpec{label: "MyGo", desc: "窗口、绘制、桌面集成", control: func() {
				pBadge(c, mygoVersion(), p.TextMuted)
			}},
			settingsRowSpec{label: "许可", desc: "AGPL-3.0-or-later · MyGo MIT", control: nil},
		)
		a.settingsGroup(c, "链接",
			settingsRowSpec{label: "MyGo 仓库", desc: "github.com/egoist/mygo", control: func() {
				pButton(c, "打开", "external", buttonGhost, func() {
					_ = mygo.Shell.OpenExternal("https://github.com/egoist/mygo")
				})
			}},
			settingsRowSpec{label: "MyGo 文档", desc: "mygo.run", control: func() {
				pButton(c, "打开", "external", buttonGhost, func() {
					_ = mygo.Shell.OpenExternal("https://mygo.run")
				})
			}},
			settingsRowSpec{label: "数据目录", desc: shortPath(a.paths.Dir), control: func() {
				pButton(c, "打开", "folder", buttonGhost, a.OpenDataFolder)
			}},
		)
	})
}

// settings switch helpers -----------------------------------------------------

func (a *App) settingBool(key string, def bool) bool {
	if value, ok := a.store.GetSetting(key); ok {
		return value == "true"
	}
	return def
}

func (a *App) switchSetting(c *ui.Context, key string, def bool, label string) {
	value := a.settingBool(key, def)
	sw := ui.Switch(c, &value).Size(40, 22).Label(label)
	if sw.Changed() {
		_ = a.store.SetSetting(key, strconv.FormatBool(value))
	}
}

func (a *App) resetSettings() {
	defaults := map[string]string{
		"default_workspace":       "",
		"default_approval":        string(domain.ApprovalBuild),
		"composer.modifier_send":  "false",
		"notify.on_complete":      "true",
		"confirm.delete":          "true",
		"ui.show_archived":        "false",
		"appearance.theme":        "system",
		agentSettingMaxSteps:      "0",
		agentSettingMaxTokens:     "0",
		agentSettingToolTimeout:   "120",
		agentSettingContextBudget: "96000",
		agentSettingSystemPrompt:  "",
	}
	for key, value := range defaults {
		_ = a.store.SetSetting(key, value)
	}
	if a.win != nil {
		a.applyTheme()
	}
	a.agentLoaded = false
	a.homeApproval = domain.ApprovalBuild
	a.homeWorkspace = ""
	a.pluginMessage = "已恢复默认设置。"
}

// profile form ---------------------------------------------------------------

func kindIndex(k domain.ProfileKind) int {
	switch k {
	case domain.ProfileAnthropic:
		return 1
	case domain.ProfileDemo:
		return 2
	default:
		return 0
	}
}

func kindFromIndex(i int) domain.ProfileKind {
	switch i {
	case 1:
		return domain.ProfileAnthropic
	case 2:
		return domain.ProfileDemo
	default:
		return domain.ProfileOpenAI
	}
}

func (a *App) newProfileForm() {
	a.profileFormID = ""
	a.profileName = ""
	a.profileKind = 0
	a.profileBaseURL = domain.ProfileOpenAI.DefaultBaseURL()
	a.profileModel = domain.ProfileOpenAI.DefaultModel()
	a.profileAPIKey = ""
	a.profileMaxTokens = 4096
	a.profileTemperature = 0.7
	a.profileError = ""
}

func (a *App) ensureProfileForm() {
	if a.profileName != "" || a.profileFormID != "" || len(a.profiles) == 0 {
		return
	}
	profile := a.activeProfile
	if profile.ID == "" {
		profile = a.profiles[0]
	}
	a.loadProfileForm(profile)
}

func (a *App) loadProfileForm(profile domain.Profile) {
	a.profileFormID = profile.ID
	a.profileName = profile.Name
	a.profileKind = kindIndex(profile.Kind)
	a.profileBaseURL = profile.BaseURL
	a.profileModel = profile.Model
	a.profileAPIKey = profile.APIKey
	a.profileMaxTokens = float64(profile.MaxTokens)
	a.profileTemperature = profile.Temperature
	a.profileError = ""
}

func (a *App) saveProfileForm() {
	name := strings.TrimSpace(a.profileName)
	if name == "" {
		a.profileError = "请填写名称。"
		return
	}
	for _, profile := range a.profiles {
		if profile.Name == name && profile.ID != a.profileFormID {
			a.profileError = "已有同名模型。"
			return
		}
	}
	apiKey := strings.TrimSpace(a.profileAPIKey)
	profile := domain.Profile{
		ID:          a.profileFormID,
		Name:        name,
		Kind:        kindFromIndex(a.profileKind),
		BaseURL:     strings.TrimSpace(a.profileBaseURL),
		Model:       strings.TrimSpace(a.profileModel),
		APIKey:      "",
		MaxTokens:   int(a.profileMaxTokens),
		Temperature: a.profileTemperature,
	}
	var err error
	if profile.ID == "" {
		profile, err = a.store.CreateProfile(profile)
	} else if existing, getErr := a.store.GetProfile(profile.ID); getErr == nil {
		if existing.Model != profile.Model {
			// The effort levels belong to the model the provider reported;
			// writing another model name invalidates them.
			existing.Efforts = nil
			existing.DefaultEffort = ""
		}
		existing.Name = profile.Name
		existing.Kind = profile.Kind
		existing.BaseURL = profile.BaseURL
		existing.Model = profile.Model
		existing.APIKey = profile.APIKey
		existing.MaxTokens = profile.MaxTokens
		existing.Temperature = profile.Temperature
		err = a.store.UpdateProfile(existing)
		profile = existing
	} else {
		err = getErr
	}
	if err != nil {
		a.profileError = err.Error()
		return
	}
	if apiKey != "" {
		if err := a.storeProfileKey(profile.ID, apiKey); err != nil {
			a.profileError = err.Error()
			return
		}
	}
	a.profileFormID = profile.ID
	a.profileError = ""
	a.ReloadProfiles()
	a.syncModels()
}

// agent form -----------------------------------------------------------------

func (a *App) loadAgentForm() {
	if a.agentLoaded {
		return
	}
	a.agentLoaded = true
	a.agentMaxSteps = float64(a.settingInt(agentSettingMaxSteps, 0))
	a.agentMaxTokens = float64(a.settingInt(agentSettingMaxTokens, 0))
	a.agentToolTimeout = float64(a.settingInt(agentSettingToolTimeout, 120))
	a.agentContextBudget = float64(a.settingInt(agentSettingContextBudget, 96000))
	a.agentSystemPrompt, _ = a.store.GetSetting(agentSettingSystemPrompt)
}

const (
	agentSettingMaxSteps      = "agent.max_steps"
	agentSettingMaxTokens     = "agent.max_tokens"
	agentSettingToolTimeout   = "agent.tool_timeout_sec"
	agentSettingContextBudget = "agent.context_budget"
	agentSettingSystemPrompt  = "agent.system_prompt"
)

func (a *App) settingInt(key string, def int) int {
	if v, ok := a.store.GetSetting(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func (a *App) saveAgentForm() {
	_ = a.store.SetSetting(agentSettingMaxSteps, strconv.Itoa(int(a.agentMaxSteps)))
	_ = a.store.SetSetting(agentSettingMaxTokens, strconv.Itoa(int(a.agentMaxTokens)))
	_ = a.store.SetSetting(agentSettingToolTimeout, strconv.Itoa(int(a.agentToolTimeout)))
	_ = a.store.SetSetting(agentSettingContextBudget, strconv.Itoa(int(a.agentContextBudget)))
	_ = a.store.SetSetting(agentSettingSystemPrompt, a.agentSystemPrompt)
}

func (a *App) chooseDefaultWorkspace() {
	if a.win == nil {
		return
	}
	dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win, Title: "默认工作区", Directory: true, ButtonLabel: "使用文件夹",
	})
	if err == nil && len(dirs) > 0 {
		_ = a.store.SetSetting("default_workspace", dirs[0])
		a.homeWorkspace = dirs[0]
		a.refreshBranch("", dirs[0])
	}
}

func mygoVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/egoist/mygo" {
				return dep.Version
			}
		}
	}
	return "dev"
}
