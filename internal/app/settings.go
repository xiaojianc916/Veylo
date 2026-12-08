package app

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/locales"
	iconset "veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/shell"
)

// settingsSidebar is the settings-mode navigation: 32 DIP rows, 8 DIP inset,
// grouped sections.
func (a *App) settingsSidebar() {
	t := theme.T()
	section := strings.Split(strings.TrimPrefix(a.router.Path(), "/settings/"), "/")[0]
	// The nav is part of the window ground, like the conversation sidebar: it
	// inherits the shell's sunken background instead of painting its own
	// chrome tone, which left a visible seam under the title bar in dark mode.
	ui.Column().Style(s.Width(shell.SidebarWidth), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Padding(t.Space.Px8)).Children(func() {
			back := ui.ButtonBase().Style(
				s.Height(shell.NavRowHeight), s.Width(s.Fill), s.Radius(t.Radius.Control),
				s.Padding(0, t.Space.Px8), s.Gap(t.Space.Px8), s.Align(s.Center),
				s.Hover(s.Background(t.Color.State.SelectedInactive)),
				// The press keeps the hover tone: the selection tint rendered
				// near-black for a held press, a visible flash on a nav row.
				s.Pressed(s.Background(t.Color.State.SelectedInactive)),
			).Label(locales.WbBack())
			back.Children(func() {
				ui.Icon(iconset.SVG(iconset.Arrow)).Style(s.FontSize(t.Size.IconMD), s.TextColor(t.Color.Fg.Muted))
				ui.Text(locales.WbBack()).Style(s.FontSize(t.Text.Label.Size), s.TextColor(t.Color.Fg.Muted), s.Grow(1))
			})
			back.OnClick(func() { a.router.Push("/") })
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

// settingsPage is the 720 DIP centered settings column, drawn by
// pattern.SettingsPage so shell and feature pages match.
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
