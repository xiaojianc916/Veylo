package app

import (
	"context"

	"github.com/egoist/mygo"

	"veylo/internal/locales"
	wcommand "veylo/internal/workbench/command"
)

// setMenu installs the native menu as a projection of the app's existing
// commands, not a second implementation.
func setMenu(a *App) {
	// Every item projects a registry command: the label, the accelerator and
	// the action come from the same entry the palette and shortcuts use.
	run := func(id string) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) {
			if a.cmdReg != nil {
				_ = a.cmdReg.Invoke(context.Background(), id, wcommand.Args{})
			}
		}
	}
	label := func(id, fallback string) string {
		if a.cmdReg != nil {
			if cmd, ok := a.cmdReg.Lookup(id); ok && cmd.Title != "" {
				return cmd.Title
			}
		}
		return fallback
	}
	accel := func(id, fallback string) string {
		if a.cmdReg != nil {
			if cmd, ok := a.cmdReg.Lookup(id); ok && len(cmd.Keys) > 0 {
				return cmd.Keys[0]
			}
		}
		return fallback
	}
	newThread := run("app.new")
	palette := run("app.palette")
	settings := run("app.settings")
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: locales.WbMenuFile(), Submenu: []*mygo.MenuItem{
			{Label: label("app.new", locales.WbNewThread()), Accelerator: accel("app.new", a.accelerator("new", "CmdOrCtrl+N")), Click: newThread},
			{Label: label("app.settings", locales.WbSettings()) + "…", Accelerator: accel("app.settings", a.accelerator("settings", "CmdOrCtrl+,")), Click: settings},
			mygo.Separator(),
			{Role: mygo.RoleClose},
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: locales.WbMenuView(), Submenu: []*mygo.MenuItem{
			{Label: label("app.palette", locales.WbCommandPalette()), Accelerator: accel("app.palette", a.accelerator("palette", "CmdOrCtrl+K")), Click: palette},
		}},
	}))
}

func (a *App) GoHome() { a.router.Push("/") }

func (a *App) OpenPalette() { a.palette.Open.Set(true) }

func (a *App) OpenSettings() { a.router.Push("/settings/general") }
