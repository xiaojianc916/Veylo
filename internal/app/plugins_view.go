package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"poietica/internal/plugins"
)

func (a *App) pluginsPage(c *ui.Context) {
	p := a.style(c)
	ui.Column(c).Fill().Background(p.Ground).Children(func() {
		ui.Row(c).Padding(20, 24, 8, 24).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, "插件").FontSize(22).Bold().TextColor(p.Text)
				ui.Text(c, "运行时插件：从磁盘加载 JavaScript，无需重新编译").
					FontSize(13).TextColor(p.TextMuted)
			})
			pButton(c, "打开文件夹", "folder", buttonSecondary, a.OpenPluginsFolder)
			pButton(c, "全部重载", "refresh", buttonSecondary, func() {
				a.plugins.ReloadAll()
				a.pluginMessage = "已重载全部插件。"
				a.pluginError = ""
			})
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).MaxWidth(900).Padding(0, 24, 24, 24).Gap(12).Children(func() {
				a.pluginsBody(c)
			})
		})
	})
}

// pluginsBody renders the manager content; the Plugins page and Settings use
// it under their own page title.
func (a *App) pluginsBody(c *ui.Context) {
	p := a.style(c)
	ui.Text(c, "插件目录下的每个子目录都包含 plugin.json 与 JavaScript 入口。插件可以贡献 agent 工具、命令、事件钩子与原生面板；每一项宿主 API 都受权限约束。").
		FontSize(12).TextColor(p.TextMuted)

	if a.pluginError != "" {
		ui.Row(c).Background(p.Card).Radius(10).Padding(10, 12).Gap(8).
			BorderWidth(0, 0, 0, 3).BorderColor(p.Danger).Children(func() {
			ui.Icon(c, icon("warning")).FontSize(14).TextColor(p.Danger)
			ui.Text(c, a.pluginError).FontSize(12).TextColor(p.Danger).Selectable().Grow(1)
			a.pIconButton(c, "x", "Dismiss", 24, false, func() { a.pluginError = "" })
		})
	}
	if a.pluginMessage != "" {
		ui.Row(c).Background(p.Card).Radius(10).Padding(10, 12).Gap(8).
			BorderWidth(0, 0, 0, 3).BorderColor(p.Success).Children(func() {
			ui.Icon(c, icon("check")).FontSize(14).TextColor(p.Success)
			ui.Text(c, a.pluginMessage).FontSize(12).TextColor(p.Text).Selectable().Grow(1)
			a.pIconButton(c, "x", "Dismiss", 24, false, func() { a.pluginMessage = "" })
		})
	}

	ui.Text(c, "内置插件").FontSize(11).FontWeight(600).TextColor(p.TextMuted).Padding(0, 2)
	for _, official := range plugins.OfficialPlugins() {
		official := official
		a.pCard(c, 14, func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("component")).FontSize(17).TextColor(p.TextMuted)
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, official.Name).FontSize(14).Bold().TextColor(p.Text)
						pBadge(c, "官方内置", p.Success)
						ui.Text(c, official.Version).FontSize(10).TextColor(p.TextSubtle)
						ui.Text(c, official.ID).Font("Consolas").FontSize(10).TextColor(p.TextSubtle)
					})
					ui.Text(c, official.Description).FontSize(12).TextColor(p.TextMuted).MaxLines(3)
				})
				pButton(c, "设置", "settings", buttonSecondary, func() {
					a.router.Push(official.Settings)
				})
			})
		})
	}

	ui.Text(c, "运行时插件").FontSize(11).FontWeight(600).TextColor(p.TextMuted).Padding(0, 2)
	infos := a.plugins.List()
	if len(infos) == 0 {
		a.pCard(c, 16, func() {
			ui.Text(c, "未安装插件").FontSize(14).Bold().TextColor(p.Text)
			ui.Text(c, "把插件文件夹放进插件目录，然后重载。").
				FontSize(12).TextColor(p.TextMuted)
		})
	}
	for _, info := range infos {
		info := info
		a.pCard(c, 14, func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("plugins")).FontSize(17).TextColor(p.TextMuted)
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, info.Name).FontSize(14).Bold().TextColor(p.Text)
						ui.Text(c, info.Version).FontSize(10).TextColor(p.TextSubtle)
						ui.Text(c, info.ID).Font("Consolas").FontSize(10).TextColor(p.TextSubtle)
						if !info.Loaded && info.Enabled {
							pBadge(c, "error", p.Danger)
						}
					})
					if info.Description != "" {
						ui.Text(c, info.Description).FontSize(12).TextColor(p.TextMuted)
					}
				})
				enabled := info.Enabled
				sw := ui.Switch(c, &enabled).Size(40, 22).Label("启用")
				if sw.Changed() {
					if err := a.plugins.SetEnabled(info.ID, enabled); err != nil {
						a.pluginError = err.Error()
					} else {
						a.pluginError = ""
					}
				}
				pButton(c, "重载", "refresh", buttonGhost, func() {
					if err := a.plugins.Reload(info.ID); err != nil {
						a.pluginError = info.Name + ": " + err.Error()
					} else {
						a.pluginMessage = info.Name + " 已重载。"
						a.pluginError = ""
					}
				})
			})
			if len(info.Permissions) > 0 {
				ui.Row(c).Gap(5).Wrap().Children(func() {
					for _, permission := range info.Permissions {
						pBadge(c, permission, p.TextMuted)
					}
				})
			}
			ui.Row(c).Gap(12).Children(func() {
				ui.Text(c, fmt.Sprintf("%d 个工具 · %d 个命令 · %d 个面板", info.Tools, info.Commands, info.Panels)).
					FontSize(11).TextColor(p.TextMuted).Grow(1)
				ui.Text(c, shortPath(info.Dir)).FontSize(10).TextColor(p.TextSubtle).SingleLine()
			})
			if info.Error != "" {
				ui.Text(c, info.Error).Font("Consolas").FontSize(11).TextColor(p.Danger).
					Selectable().MaxLines(6)
			}
		})
	}

	panels := a.plugins.Panels()
	if len(panels) > 0 {
		ui.Text(c, "面板").FontSize(14).Bold().TextColor(p.Text).PaddingTop(6)
		ui.Row(c).Gap(8).Wrap().Children(func() {
			for _, panel := range panels {
				panel := panel
				pButton(c, panel.PluginName+": "+panel.Title, "plugins", buttonSecondary, func() {
					a.router.Push("/plugins/panel/" + panel.PluginID + "/" + panel.ID)
				})
			}
		})
	}
	commands := a.plugins.Commands()
	if len(commands) > 0 {
		ui.Text(c, "命令").FontSize(14).Bold().TextColor(p.Text).PaddingTop(6)
		ui.Column(c).Gap(4).Children(func() {
			for _, command := range commands {
				command := command
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, command.Title).FontSize(12).TextColor(p.Text).Grow(1)
					ui.Text(c, command.PluginName).FontSize(10).TextColor(p.TextSubtle)
					pButton(c, "运行", "", buttonGhost, func() {
						out, err := a.plugins.RunCommand(command.PluginID, command.ID)
						if err != nil {
							a.pluginError = err.Error()
							return
						}
						a.pluginError = ""
						if strings.TrimSpace(out) == "" {
							a.pluginMessage = command.Title + " 已运行。"
						} else {
							a.pluginMessage = out
						}
					})
				})
			}
		})
	}
}

func (a *App) pluginPanel(c *ui.Context, pluginID, panelID string) {
	p := a.style(c)
	var ref *plugins.PanelRef
	for _, panel := range a.plugins.Panels() {
		if panel.PluginID == pluginID && panel.ID == panelID {
			copied := panel
			ref = &copied
			break
		}
	}
	ui.Column(c).Fill().Background(p.Ground).Children(func() {
		ui.Row(c).Height(44).Padding(0, 20).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
			a.pIconButton(c, "arrow", "返回插件", 28, false, func() {
				a.router.Push("/plugins")
			})
			title := panelID
			sub := pluginID
			if ref != nil {
				title = ref.Title
				sub = ref.PluginName
			}
			ui.Column(c).Grow(1).Gap(1).Children(func() {
				ui.Text(c, title).FontSize(14).Bold().TextColor(p.Text)
				ui.Text(c, sub).FontSize(11).TextColor(p.TextMuted)
			})
			pButton(c, "重载", "refresh", buttonGhost, func() {
				if err := a.plugins.Reload(pluginID); err != nil {
					a.pluginError = err.Error()
				}
			})
		})
		if ref == nil {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Text(c, "这个面板已不可用。").FontSize(14).TextColor(p.TextMuted)
			})
			return
		}
		inputs := a.panelInputs(pluginID, panelID)
		node, err := a.plugins.RenderPanel(pluginID, panelID, inputs)
		if err != nil {
			ui.Column(c).Padding(24).Gap(8).Children(func() {
				ui.Text(c, "面板渲染失败").FontSize(14).Bold().TextColor(p.Danger)
				ui.Text(c, err.Error()).Font("Consolas").FontSize(11).TextColor(p.Danger).Selectable()
			})
			return
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(contentWidth).Margin(0, ui.Auto).
				Padding(16, 24, 24, 24).Children(func() {
				a.renderNode(c, pluginID, panelID, node)
			})
		})
	})
}

func (a *App) panelInputs(pluginID, panelID string) map[string]string {
	prefix := pluginID + "/" + panelID + "/"
	out := map[string]string{}
	for k, v := range a.pluginInputs {
		if strings.HasPrefix(k, prefix) {
			out[strings.TrimPrefix(k, prefix)] = v
		}
	}
	return out
}

func (a *App) runPanelAction(pluginID, panelID, action string) {
	if action == "" {
		return
	}
	if err := a.plugins.RunAction(pluginID, panelID, action, a.panelInputs(pluginID, panelID)); err != nil {
		a.pluginError = err.Error()
	}
}

func (a *App) renderNode(c *ui.Context, pluginID, panelID string, n plugins.Node) {
	p := a.style(c)
	switch n.Type {
	case "column":
		col := ui.Column(c).Gap(n.Gap).Padding(n.Padding)
		if n.Align != "" {
			col.AlignItems(alignOf(n.Align))
		}
		col.Children(func() {
			for _, ch := range n.Children {
				a.renderNode(c, pluginID, panelID, ch)
			}
		})
	case "row":
		row := ui.Row(c).Gap(n.Gap).Padding(n.Padding).AlignItems(ui.Center)
		if n.Align != "" {
			row.Justify(alignOf(n.Align))
		}
		row.Children(func() {
			for _, ch := range n.Children {
				a.renderNode(c, pluginID, panelID, ch)
			}
		})
	case "text":
		el := ui.Text(c, n.Text).FontSize(14).TextColor(p.Text)
		if n.Bold {
			el.Bold()
		}
		if n.Muted {
			el.TextColor(p.TextMuted)
		}
	case "heading":
		ui.Text(c, n.Text).FontSize(20).Bold().TextColor(p.Text)
	case "muted":
		ui.Text(c, n.Text).FontSize(12).TextColor(p.TextMuted)
	case "divider":
		a.pDivider(c)
	case "spacer":
		ui.Spacer(c)
	case "badge":
		pBadge(c, n.Text, p.TextMuted)
	case "code":
		ui.Text(c, n.Text).Font("Consolas").FontSize(12).Selectable().
			Padding(10).Radius(8).Background(p.Drawer).MaxLines(30)
	case "progress":
		v := float64(n.Level)
		if v > 1 {
			v /= 100
		}
		ui.Progress(c, v).Width(220)
	case "button", "primary_button":
		label := n.Text
		if label == "" {
			label = "Run"
		}
		variant := buttonSecondary
		if n.Type == "primary_button" {
			variant = buttonPrimary
		}
		action := n.Action
		pButton(c, label, "", variant, func() { a.runPanelAction(pluginID, panelID, action) })
	case "input":
		key := plugins.InputKey(pluginID, panelID, n.ID)
		val, ok := a.pluginInputs[key]
		if !ok {
			val = n.Value
		}
		in := a.pInput(c, &val, n.Placeholder, n.ID)
		if in.Changed() {
			a.pluginInputs[key] = val
		}
	}
}

func alignOf(s string) ui.Align {
	switch s {
	case "center":
		return ui.Center
	case "end":
		return ui.End
	default:
		return ui.Start
	}
}
