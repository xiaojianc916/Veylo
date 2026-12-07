package app

import (
	"github.com/egoist/mygo"

	"veylo/internal/locales"
)

// setMenu installs the native menu as a projection of the app's existing
// commands, not a second implementation.
func setMenu(a *App) {
	newThread := func(*mygo.MenuItem, *mygo.Window) { a.GoHome() }
	palette := func(*mygo.MenuItem, *mygo.Window) { a.OpenPalette() }
	settings := func(*mygo.MenuItem, *mygo.Window) { a.OpenSettings() }
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: locales.WbMenuFile(), Submenu: []*mygo.MenuItem{
			{Label: locales.WbNewThread(), Accelerator: a.accelerator("new", "CmdOrCtrl+N"), Click: newThread},
			{Label: locales.WbSettings() + "…", Accelerator: a.accelerator("settings", "CmdOrCtrl+,"), Click: settings},
			mygo.Separator(),
			{Role: mygo.RoleClose},
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: locales.WbMenuView(), Submenu: []*mygo.MenuItem{
			{Label: locales.WbCommandPalette(), Accelerator: a.accelerator("palette", "CmdOrCtrl+K"), Click: palette},
		}},
	}))
}

func (a *App) GoHome() { a.router.Push("/") }

func (a *App) OpenPalette() { a.palette.Open = true }

func (a *App) OpenSettings() { a.router.Push("/settings/general") }
