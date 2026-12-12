package app

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	iconset "veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

func (a *App) settingsSidebar() {
	t := theme.T()
	section := strings.Split(strings.TrimPrefix(a.router.Path(), "/settings/"), "/")[0]
	ui.Column().Style(s.Width(s.Percent(100)), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Padding(t.Space.Px8)).Children(func() {
			comp.NavRow(comp.NavRowProps{
				Label: locales.WbBack(), Icon: iconset.Arrow,
				OnClick: func() { a.router.Push("/") },
			})
		})
		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Column().Style(s.Padding(t.Space.Px8, t.Space.Px8, t.Space.Px16, t.Space.Px8), s.Gap(t.Space.Px16)).Children(func() {
				for _, group := range a.settingsNavGroups() {
					ui.Column().Style(s.Gap(t.Space.Px2)).Children(func() {
						for _, page := range group {
							key := page.Key
							icon := page.Icon
							shellNavRow(page.Title, icon, section == key, func() {
								a.router.Push("/settings/" + key)
							})
						}
					})
				}
			})
		})
	})
}

func (a *App) settingsPage(title string, body func()) {
	pattern.SettingsPage(pattern.SettingsPageProps{Title: title, Body: body})
}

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
