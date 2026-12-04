// Poietica is a native Go rewrite of the Poietica AI workbench, built on MyGo.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"poietica/internal/app"
	"poietica/internal/platform"
)

// Version is the application version shown in the UI and About page.
const Version = "1.0.0"

func main() {
	dataDir, err := platform.DataDir()
	if err != nil {
		slog.Error("find data directory", "err", err)
		os.Exit(1)
	}
	if err := platform.EnsureDirs(dataDir); err != nil {
		slog.Error("create data directory", "err", err)
		os.Exit(1)
	}
	paths := platform.PathsFor(dataDir)
	logger, closeLog, err := platform.NewLogger(paths.LogFile)
	if err != nil {
		logger = slog.Default()
		closeLog = func() {}
	}
	slog.SetDefault(logger)

	a, err := app.New(app.Options{DataDir: dataDir, Version: Version, Logger: logger})
	if err != nil {
		logger.Error("start Poietica", "err", err)
		closeLog()
		os.Exit(1)
	}

	a.ApplyTheme()

	ctx, cancel := context.WithCancel(context.Background())
	a.StartBackground(ctx)

	mygo.App.WhenReady(func() {
		setMenu(a)
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:             "Poietica",
			Width:             1280,
			Height:            820,
			MinWidth:          960,
			MinHeight:         600,
			StateKey:          paths.WindowKey,
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			Content:           ui.View(a.View()),
		})
		a.AttachWindow(win)
	})

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		cancel()
		a.Close()
		closeLog()
	})

	if err := mygo.App.Run(); err != nil {
		logger.Error("run", "err", err)
		closeLog()
		os.Exit(1)
	}
}

func setMenu(a *app.App) {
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
