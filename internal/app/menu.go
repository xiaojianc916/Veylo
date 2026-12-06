package app

import "github.com/egoist/mygo"

// setMenu installs the native menu. Every item calls a command the app already
// exposes; the menu bar is a projection of those commands, not a second
// implementation.
//
// This moves to app/menu.go's registry-driven projection once workbench/command
// lands; the shape is kept so the move is mechanical.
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

// GoHome opens the new-conversation surface.
func (a *App) GoHome() { a.router.Push("/") }

// OpenPalette opens the command palette.
func (a *App) OpenPalette() { a.palette.Open = true }

// OpenSettings opens the first settings page.
func (a *App) OpenSettings() { a.router.Push("/settings/general") }
