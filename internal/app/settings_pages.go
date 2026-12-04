package app

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"poietica/internal/plugins"
)

// The settings pages that exist mainly as product surfaces around the agent
// runtime and the extension system. They share the settings page/group/row
// primitives from settings.go so their geometry stays identical to the rest of
// Settings.

func (a *App) modelRolesPage(c *ui.Context) {
	a.settingsPage(c, "模型角色", func() {
		a.settingsGroup(c, "对话与任务",
			settingsRowSpec{label: "快速任务", desc: "短问答、标题、轻量改写使用的模型", control: func() {
				a.roleModelPicker(c, "fast")
			}},
			settingsRowSpec{label: "深度思考", desc: "复杂推理与长任务使用的模型", control: func() {
				a.roleModelPicker(c, "deep")
			}},
			settingsRowSpec{label: "子任务", desc: "agent_task 子代理使用的模型", control: func() {
				a.roleModelPicker(c, "subagent")
			}},
		)
		a.settingsGroup(c, "专用能力",
			settingsRowSpec{label: "视觉", desc: "需要读图时使用的模型", control: func() {
				a.roleModelPicker(c, "vision")
			}},
			settingsRowSpec{label: "标题生成", desc: "自动命名新对话使用的模型", control: func() {
				a.roleModelPicker(c, "title")
			}},
		)
		a.settingsGroup(c, "说明",
			settingsRowSpec{label: "跟随默认", desc: "没有单独指定时使用「模型」页的默认模型（" + a.defaultModelName() + "）"},
		)
	})
}

func (a *App) defaultModelName() string {
	if a.activeProfile.Name != "" {
		return a.activeProfile.Name
	}
	return "未配置"
}

func (a *App) roleModelPicker(c *ui.Context, role string) {
	key := "model_role." + role
	current, _ := a.store.GetSetting(key)
	label := "跟随默认"
	if current != "" {
		if name := a.profileNameByID(current); name != "" {
			label = name
		}
	}
	a.pMenuChip(c, label, func(m *ui.Menu) {
		if m.Item("跟随默认").Radio(current == "").Chosen() {
			_ = a.store.SetSetting(key, "")
		}
		for _, profile := range a.profiles {
			profile := profile
			if m.Item(profile.Name).Radio(profile.ID == current).Chosen() {
				_ = a.store.SetSetting(key, profile.ID)
			}
		}
	}).Width(190)
}

func (a *App) memoryPage(c *ui.Context) {
	p := a.style(c)
	if !a.memoryNotesLoad {
		a.memoryNotes, _ = a.store.GetSetting("agent.memory.notes")
		a.memoryNotesLoad = true
	}
	workspace := a.defaultWorkspace()
	agentsPath := ""
	hasAgents := false
	if workspace != "" {
		agentsPath = filepath.Join(workspace, "AGENTS.md")
		if info, err := os.Stat(agentsPath); err == nil && !info.IsDir() {
			hasAgents = true
		}
	}
	a.settingsPage(c, "记忆", func() {
		a.settingsGroup(c, "记忆",
			settingsRowSpec{label: "启用记忆", desc: "让 agent 在对话之间保留工作区约定；关闭后仍会读取 AGENTS.md", control: func() {
				a.switchSetting(c, "agent.memory.enabled", true, "启用记忆")
			}},
			settingsRowSpec{label: "写入前确认", desc: "把新的长期记忆写进工作区前先询问", control: func() {
				a.switchSetting(c, "agent.memory.confirm", true, "写入前确认")
			}},
		)
		state := "工作区还没有 AGENTS.md"
		if workspace == "" {
			state = "还没有选择工作区"
		} else if hasAgents {
			state = "已读取工作区的 AGENTS.md"
		}
		a.settingsGroup(c, "工作区",
			settingsRowSpec{label: "AGENTS.md", desc: agentsPath, control: func() {
				label := "打开"
				if !hasAgents {
					label = "创建"
				}
				pButton(c, label, "folder", buttonGhost, func() {
					if workspace == "" {
						a.ChooseWorkspace()
						return
					}
					if !hasAgents {
						if err := os.WriteFile(agentsPath, []byte("# Workspace instructions\n\n"), 0o644); err != nil {
							a.pluginError = err.Error()
							return
						}
					}
					if err := mygo.Shell.OpenPath(agentsPath); err != nil {
						a.pluginError = err.Error()
					}
				})
			}},
			settingsRowSpec{label: "当前状态", desc: state, control: func() {
				label := "未创建"
				if hasAgents {
					label = "已就绪"
				}
				pBadge(c, label, p.TextMuted)
			}},
		)
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, "长期记忆").FontSize(11).FontWeight(600).TextColor(p.TextMuted).Padding(0, 2)
			a.pTextArea(c, &a.memoryNotes, 4, 10, "写进每个系统提示词的长期偏好…", "长期记忆")
		})
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			pButton(c, "保存记忆", "", buttonPrimary, func() {
				_ = a.store.SetSetting("agent.memory.notes", a.memoryNotes)
			})
		})
	})
}

func (a *App) personaPage(c *ui.Context) {
	tone, _ := a.store.GetSetting("agent.persona.tone")
	if tone == "" {
		tone = "默认"
	}
	language, _ := a.store.GetSetting("agent.persona.language")
	if language == "" {
		language = "简体中文"
	}
	a.settingsPage(c, "个性化", func() {
		a.settingsGroup(c, "回答",
			settingsRowSpec{label: "语气", desc: "影响回答的详略与措辞", control: func() {
				a.pMenuChip(c, tone, func(m *ui.Menu) {
					for _, option := range []string{"默认", "简洁", "详细"} {
						option := option
						if m.Item(option).Radio(tone == option).Chosen() {
							_ = a.store.SetSetting("agent.persona.tone", option)
						}
					}
				}).Width(190)
			}},
			settingsRowSpec{label: "界面与回答语言", desc: "界面文案与 agent 默认回答语言", control: func() {
				a.pMenuChip(c, language, func(m *ui.Menu) {
					for _, option := range []string{"简体中文", "English"} {
						option := option
						if m.Item(option).Radio(language == option).Chosen() {
							_ = a.store.SetSetting("agent.persona.language", option)
						}
					}
				}).Width(190)
			}},
		)
		a.settingsGroup(c, "提示词",
			settingsRowSpec{label: "系统提示词追加", desc: "追加到每个系统提示词末尾的额外指令", control: func() {
				pButton(c, "编辑", "pencil", buttonGhost, func() { a.router.Push("/settings/agent") })
			}},
			settingsRowSpec{label: "工作区约定", desc: "AGENTS.md 由「记忆」页管理", control: func() {
				pButton(c, "打开", "arrow", buttonGhost, func() { a.router.Push("/settings/memory") })
			}},
		)
	})
}

func (a *App) skillsPage(c *ui.Context) {
	p := a.style(c)
	infos := a.plugins.List()
	sort.Slice(infos, func(i, j int) bool { return strings.ToLower(infos[i].Name) < strings.ToLower(infos[j].Name) })
	query := strings.ToLower(strings.TrimSpace(a.skillQuery))
	a.settingsPage(c, "技能", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			search := a.pInput(c, &a.skillQuery, "搜索名称、说明或路径", "搜索技能")
			search.Grow(1).Height(30)
			a.pMenuChip(c, "全部来源", func(m *ui.Menu) {
				if m.Item("全部来源").Chosen() {
					a.skillQuery = ""
				}
				if m.Item("从文件夹安装").Chosen() {
					a.OpenPluginsFolder()
				}
				if m.Item("从 zip 安装").Chosen() {
					a.skillMessage = "把技能包解压到插件目录，运行时会在下一次扫描时加载。"
				}
			})
			pButton(c, "安装", "plus", buttonSecondary, a.OpenPluginsFolder)
		})
		if a.skillMessage != "" {
			ui.Text(c, a.skillMessage).FontSize(11).TextColor(p.TextMuted)
		}
		var shown []plugins.Info
		for _, info := range infos {
			if query != "" && !strings.Contains(strings.ToLower(info.Name+" "+info.Description+" "+info.ID), query) {
				continue
			}
			shown = append(shown, info)
		}
		if len(shown) == 0 {
			a.pCard(c, 16, func() {
				ui.Text(c, "没有匹配的技能").FontSize(14).FontWeight(500).TextColor(p.Text)
				ui.Text(c, "技能就是运行时插件：放进插件目录后无需重新编译。").
					FontSize(12).TextColor(p.TextMuted)
			})
			return
		}
		ui.Column(c).Background(p.Card).Radius(10).Border(1, p.CardBorder).Children(func() {
			for i, info := range shown {
				info := info
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(settingsDivider(p)).Margin(0, 14)
				}
				row := ui.ButtonBase(c).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Center).
					Label("查看 " + info.Name)
				if row.Hovered() {
					row.Background(p.MenuHover)
				}
				row.Children(func() {
					ui.Icon(c, icon("package")).FontSize(16).TextColor(p.TextMuted)
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, info.Name).FontSize(13).FontWeight(500).TextColor(p.Text)
							pBadge(c, "本机", p.TextMuted)
							ui.Text(c, info.Version).FontSize(10).TextColor(p.TextSubtle)
						})
						if info.Description != "" {
							ui.Text(c, info.Description).FontSize(11).TextColor(p.TextMuted).SingleLine()
						}
					})
					ui.Text(c, "查看文档").FontSize(11).TextColor(p.TextSubtle)
					ui.Icon(c, icon("chevron-right")).FontSize(13).TextColor(p.TextSubtle)
				})
				row.OnClick(func() { a.openSkillDocument(info) })
			}
		})
	})
}

func (a *App) mcpPage(c *ui.Context) {
	p := a.style(c)
	a.settingsPage(c, "MCP", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			search := a.pInput(c, &a.mcpQuery, "搜索 MCP 服务器", "搜索 MCP 服务器")
			search.Grow(1).Height(30)
			pBadge(c, "MCP 1", p.TextMuted)
			pButton(c, "添加服务器", "plus", buttonSecondary, func() {
				a.mcpMessage = "MCP 服务器通过工具注册表接入；把配置放进插件目录即可在下次扫描时加载。"
			})
		})
		if a.mcpMessage != "" {
			ui.Text(c, a.mcpMessage).FontSize(11).TextColor(p.TextMuted)
		}
		enabled := a.settingBool("mcp.automations.enabled", true)
		a.settingsGroup(c, "已安装",
			settingsRowSpec{label: "poietica-automations", desc: "内置 · 自动化引擎 · stdio", control: func() {
				toggle := ui.Switch(c, &enabled).Size(40, 22).Label("启用 poietica-automations")
				if toggle.Changed() {
					_ = a.store.SetSetting("mcp.automations.enabled", strconv.FormatBool(enabled))
				}
			}},
		)
		a.pCard(c, 16, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("plug")).FontSize(16).TextColor(p.TextMuted)
				ui.Text(c, "还没有其他 MCP 服务器").FontSize(13).FontWeight(500).TextColor(p.Text)
			})
			ui.Text(c, "MCP 客户端是工具注册表的扩展点：服务器提供的工具会进入与内置工具相同的权限与审批管线。").
				FontSize(12).TextColor(p.TextMuted)
		})
	})
}

func (a *App) capabilitiesPage(c *ui.Context) {
	a.settingsPage(c, "电脑控制", func() {
		a.settingsGroup(c, "能力",
			settingsRowSpec{label: "电脑操控", desc: "让它看屏幕、移动鼠标、敲键盘替你操作这台电脑", control: func() {
				a.switchSetting(c, "capabilities.computer_use", false, "电脑操控")
			}},
			settingsRowSpec{label: "浏览器控制", desc: "让 agent 用它自带的浏览器打开和操作网页", control: func() {
				a.switchSetting(c, "capabilities.browser_control", true, "浏览器控制")
			}},
		)
		a.settingsGroup(c, "风险",
			settingsRowSpec{label: "高风险能力", desc: "电脑操控能执行任何鼠标与键盘操作；开启前请确认当前工作区可信", control: func() {
				pBadge(c, "需要确认", a.style(c).Warning)
			}},
			settingsRowSpec{label: "当前版本", desc: "浏览器控制已接入右侧浏览器面板；电脑操控等待原生输入 sidecar"},
		)
	})
}

func (a *App) proxyPage(c *ui.Context) {
	p := a.style(c)
	a.settingsPage(c, "反向代理", func() {
		a.settingsGroup(c, "代理",
			settingsRowSpec{label: "启用反向代理", desc: "把模型请求交给本机反向代理转发", control: func() {
				a.switchSetting(c, "proxy.enabled", false, "启用反向代理")
			}},
			settingsRowSpec{label: "代理地址", desc: "默认 http://127.0.0.1:8787", control: func() {
				if !a.proxyAddrLoad {
					a.proxyAddress, _ = a.store.GetSetting("proxy.address")
					if a.proxyAddress == "" {
						a.proxyAddress = "http://127.0.0.1:8787"
					}
					a.proxyAddrLoad = true
				}
				field := a.pInput(c, &a.proxyAddress, "http://127.0.0.1:8787", "代理地址").Width(220)
				if field.Submitted() {
					_ = a.store.SetSetting("proxy.address", a.proxyAddress)
				}
			}},
		)
		a.settingsGroup(c, "账号",
			settingsRowSpec{label: "WorkBuddy", desc: "登录后可以查看积分、签到与反代额度", control: func() {
				pButton(c, "登录 WorkBuddy", "external", buttonSecondary, func() {
					a.proxyMessage = "此版本未接入 WorkBuddy 账号；反向代理将通过运行时插件接入。"
				})
			}},
		)
		if a.proxyMessage != "" {
			ui.Text(c, a.proxyMessage).FontSize(11).TextColor(p.TextMuted)
		}
		a.pCard(c, 16, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("component")).FontSize(16).TextColor(p.TextMuted)
				ui.Text(c, "还没有账号").FontSize(13).FontWeight(500).TextColor(p.Text)
			})
			ui.Text(c, "反向代理账号、积分与签到属于外部服务，本版本只保留设置入口与扩展点。").
				FontSize(12).TextColor(p.TextMuted)
		})
	})
}
