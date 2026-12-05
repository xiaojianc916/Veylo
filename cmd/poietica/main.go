// Poietica is a native Go application built on MyGo.
//
// main only parses the command line and hands control to app.Run. Every
// decision about the data directory, the window, plugins and shutdown lives in
// the composition root.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"poietica/internal/app"
)

// version is injected at build time with
// -ldflags "-X main.version=1.2.3". The default marks a development build.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(app.Run(ctx, app.RunOptions{Version: version, Args: os.Args[1:]}))
}
