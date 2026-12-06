package app

import "github.com/egoist/mygo"

// setMenu installs the native menu as a projection of the app's existing
// commands, not a second implementation.
func setMenu(a *App) {
	newThread := func(*mygo.MenuItem, *mygo.Window) { a.GoHome() }
	palette := func(*mygo.MenuItem, *mygo.Window) { a.OpenPalette() }
	settings := func(*mygo.MenuItem, *mygo.Window) { a.OpenSettings() }
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "File", Submenu: []*mygo.MenuItem{
			{Label: "New Thread", Accelerator: "CmdOrCtrl+N", Click: newThread},
			{Label: "Settings…", Accelerator: "CmdOrCtrl+,", Click: settings},
			mygo.Separator(),
			{Role: mygo.RoleClose},
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "View", Submenu: []*mygo.MenuItem{
			{Label: "Command Palette…", Accelerator: "CmdOrCtrl+K", Click: palette},
		}},
	}))
}

func (a *App) GoHome() { a.router.Push("/") }

func (a *App) OpenPalette() { a.palette.Open = true }

func (a *App) OpenSettings() { a.router.Push("/settings/general") }
