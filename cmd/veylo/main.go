package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"veylo/internal/app"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(app.Run(ctx, app.RunOptions{Version: version, Args: os.Args[1:]}))
}
