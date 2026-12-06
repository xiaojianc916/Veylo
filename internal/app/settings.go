package app

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/shell"
)

// settingsSidebar is the settings-mode navigation, matching Veylo's
// settings-navigation geometry: 32 DIP rows, 8 DIP inset, grouped sections.
func (a *App) settingsSidebar(c *ui.Context) {
	t := theme.T(c)
	section := strings.Split(strings.TrimPrefix(a.router.Path(), "/settings/"), "/")[0]
	// The nav is part of the window ground, like the conversation sidebar: it
	// inherits the shell's sunken background instead of painting its own
	// chrome tone, which left a visible seam under the title bar in dark mode.
	ui.Column(c).Width(shell.SidebarWidth).FillHeight().Children(func() {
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
				for _, group := range a.settingsNavGroups() {
					ui.Column(c).Gap(t.Space.Px2).Children(func() {
						for _, page := range group {
							key := page.Key
							icon := page.Icon
							shellNavRow(c, page.Title, icon, section == key, func() {
								a.router.Push("/settings/" + key)
							})
						}
					})
				}
			})
		})
	})
}

type settingsRowSpec struct {
	label   string
	desc    string
	control func()
}

// settingsPage is the 720 DIP centered settings column. It is pattern.SettingsPage,
// the one settings frame, so the shell's own pages and the feature pages match.
func (a *App) settingsPage(c *ui.Context, title string, body func()) {
	pattern.SettingsPage(c, pattern.SettingsPageProps{Title: title, Body: body})
}

// settingsGroup is one titled surface of rows, as pattern.SettingsSection.
func (a *App) settingsGroup(c *ui.Context, title string, rows ...settingsRowSpec) {
	pattern.SettingsSection(c, pattern.SettingsSectionProps{
		Title: title,
		Build: func() {
			for i, row := range rows {
				row := row
				pattern.SettingsRow(c, pattern.SettingsRowProps{
					Title: row.label, Description: row.desc, Divider: i > 0,
					Control: row.control,
				})
			}
		},
	})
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
