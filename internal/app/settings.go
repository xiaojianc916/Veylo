package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"poietica/internal/base/setting"
)

// settingsSection is one settings navigation row.
type settingsSection struct {
	id, title, icon string
}

func settingsGroups() [][]settingsSection {
	return [][]settingsSection{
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
			{"subagents", "子代理", "cpu"},
			{"capabilities", "电脑控制", "monitor"},
			{"proxy", "反向代理", "component"},
		},
		{
			{"usage", "用量", "chart"},
			{"archived", "已归档", "archive"},
			{"storage", "存储", "folder"},
			{"about", "关于", "message"},
		},
	}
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
				for _, group := range settingsGroups() {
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

// settings renders the two pages that still need the legacy palette helpers.
// The other sections are owned by features/models, features/preferences and
// features/integrations and never reach this switch.
func (a *App) settings(c *ui.Context, section string) {
	section = strings.Split(section, "/")[0]
	switch section {
	case "archived":
		a.archivedPage(c)
	case "proxy":
		a.workbuddyPage(c)
	}
}

// settingBool reads a boolean preference.
func (a *App) settingBool(key string, def bool) bool {
	if a.settingsStore == nil {
		return def
	}
	value, err := setting.GetBool(context.Background(), a.settingsStore, setting.Workspace{}, key)
	if err != nil {
		return def
	}
	return value
}

// applyTheme resolves appearance.theme and hands it to MyGo. It is safe
// before App.Run.
func (a *App) applyTheme() {
	mode, _, _ := a.appearancePrefs()
	source := mygo.ThemeSystem
	switch mode {
	case "light":
		source = mygo.ThemeLight
	case "dark":
		source = mygo.ThemeDark
	}
	mygo.Theme.SetSource(source)
}
