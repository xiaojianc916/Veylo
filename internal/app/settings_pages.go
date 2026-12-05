package app

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
