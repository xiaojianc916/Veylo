package app

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"poietica/internal/locales"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/theme"
	"poietica/internal/workbench/shell"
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
func (a *App) settingsSidebar(c *ui.Context) {
	t := theme.T(c)
	section := strings.Split(strings.TrimPrefix(a.router.Path(), "/settings/"), "/")[0]
	ui.Column(c).Width(shell.SidebarWidth).FillHeight().Background(t.Color.Bg.Chrome).Children(func() {
		ui.Row(c).Padding(t.Space.Px8).Children(func() {
			back := ui.ButtonBase(c).Height(shell.NavRowHeight).FillWidth().Radius(t.Radius.Control).
				Padding(0, t.Space.Px8).Gap(t.Space.Px8).AlignItems(ui.Center).Label(locales.WbBack())
			if back.Hovered() {
				back.Background(t.Color.State.SelectedInactive)
			}
			back.Children(func() {
				ui.Icon(c, icon("arrow")).FontSize(t.Size.IconMD).TextColor(t.Color.Fg.Muted)
				ui.Text(c, locales.WbBack()).FontSize(t.Text.Label.Size).TextColor(t.Color.Fg.Muted).Grow(1)
			})
			back.OnClick(func() { a.router.Push("/") })
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(t.Space.Px8, t.Space.Px8, t.Space.Px16, t.Space.Px8).Gap(t.Space.Px16).Children(func() {
				for _, group := range settingsGroups() {
					ui.Column(c).Gap(t.Space.Px2).Children(func() {
						for _, item := range group {
							item := item
							shellNavRow(c, item.title, item.icon, section == item.id, func() {
								a.router.Push("/settings/" + item.id)
							})
						}
					})
				}
			})
		})
		// The footer matches the chat sidebar's padding exactly, so switching
		// between the two sidebars never moves the icon buttons.
		ui.Row(c).Padding(t.Space.Px8).Gap(t.Space.Px4).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			shellIconButton(c, "help", locales.WbHelpAbout(), shell.IconButton,
				section == "about", func() { a.router.Push("/settings/about") })
			shellIconButton(c, "settings", locales.WbSettings(), shell.IconButton, true, func() {
				a.router.Push("/settings/general")
			})
		})
	})
}

// settingsPage is the 720 DIP centered settings column.
func (a *App) settingsPage(c *ui.Context, title string, body func()) {
	t := theme.T(c)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(720).Margin(0, ui.Auto).
			Padding(28, 32, 56, 32).
			Gap(t.Space.Px24).Children(func() {
			comp.Text(c, comp.TextProps{Text: title, Style: t.Text.PageTitle, Color: t.Color.Fg.Default})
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
	t := theme.T(c)
	ui.Column(c).Gap(t.Space.Px8).Children(func() {
		if title != "" {
			comp.Text(c, comp.TextProps{Text: title, Style: t.Text.Label, Color: t.Color.Fg.Muted}).Padding(0, t.Space.Px2)
		}
		surface := ui.Column(c).Background(t.Color.Bg.Surface).Radius(10).
			Border(t.Border.Default, t.Color.Border.Card).Clip()
		surface.Children(func() {
			for i, row := range rows {
				if i > 0 {
					ui.Box(c).Height(t.Border.Default).FillWidth().
						Background(t.Color.Border.Divider).Margin(0, 14)
				}
				row := row
				ui.Row(c).Padding(11, 14).Gap(16).
					AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(t.Space.Px2).Children(func() {
						ui.Text(c, row.label).FontSize(13).FontWeight(500).
							TextColor(t.Color.Fg.Default)
						if row.desc != "" {
							ui.Text(c, row.desc).FontSize(t.Text.Caption.Size).TextColor(t.Color.Fg.Muted)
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

// settings renders the shell-owned pages. Every
// other section is owned by a feature or a bundled extension.
func (a *App) settings(c *ui.Context, section string) {
	section = strings.Split(section, "/")[0]
	switch section {
	case "usage":
		a.usageSettingsPage(c)
	case "archived":
		a.archivedPage(c)
	}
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
