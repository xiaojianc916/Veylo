package app

import (
	"context"
	"fmt"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"veylo/internal/base/logx"
	"veylo/internal/base/paths"
	"veylo/internal/locales"
	"veylo/internal/platform"
)

// RunOptions is what main passes to Run.
type RunOptions struct {
	// Version is the build version, injected with -ldflags.
	Version string
	// Args are the command line arguments after the program name,
	// forwarded to the first instance by the single-instance lock.
	Args []string
}

// Run is the composition root's entry point: it takes the single-instance
// lock, resolves the data directory, opens logging, runs the event loop until
// quit, and returns the process exit code.
func Run(ctx context.Context, opts RunOptions) int {
	// One database, one writer. A second launch hands its arguments to the
	// first instance and exits before touching anything.
	if !mygo.App.RequestSingleInstanceLock() {
		return 0
	}

	dataDir, err := platform.DataDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "veylo: find data directory:", err)
		return 1
	}
	layout := paths.New(dataDir)
	if err := layout.Ensure(); err != nil {
		fmt.Fprintln(os.Stderr, "veylo: create data directory:", err)
		return 1
	}
	logger, err := logx.Open(logx.Options{Path: layout.LogFile(), Stderr: true})
	if err != nil {
		fmt.Fprintln(os.Stderr, "veylo: open log:", err)
		return 1
	}
	defer logger.Close()

	a, err := New(Options{DataDir: dataDir, Version: opts.Version, Logger: logger.Logger, Redactor: logger.Redactor})
	if err != nil {
		logger.Error("start Veylo", "err", err)
		return 1
	}

	a.ApplyTheme()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	mygo.App.WhenReady(func() {
		setMenu(a)
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:             locales.WbAppName(),
			Width:             1280,
			Height:            820,
			MinWidth:          960,
			MinHeight:         600,
			StateKey:          layout.WindowKey(),
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			// The window paints the product's ground before the first frame,
			// so a resize or a slow first paint never shows the system color.
			BackgroundColor: "light-dark(#ffffff, #181818)",
			Content:         ui.View(a.View()),
		})
		a.AttachWindow(win)
		// Modules start after the first frame exists, per plan 3.5 step 9;
		// nothing on the first screen waits for a database scan or a network
		// handshake.
		a.StartBackground(runCtx)
	})

	// A language change rebuilds the native menu and title: they are not part
	// of the immediate-mode view tree.
	mygo.App.OnLocaleChanged(func(string) {
		setMenu(a)
		a.SetWindowTitle(locales.WbAppName())
		// Plugin-visible strings are resolved at load time, so re-read the
		// manifests for the new language.
		if a.plugins != nil {
			a.plugins.ReloadAll()
		}
	})

	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		a.FocusWindow()
	})

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		cancel()
		a.Close()
	})

	if err := mygo.App.Run(); err != nil {
		logger.Error("run", "err", err)
		return 1
	}
	return 0
}
