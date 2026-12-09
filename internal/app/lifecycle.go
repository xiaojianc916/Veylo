package app

import (
	"context"
	"time"
)

// startModules runs the module contract in construction order. Each Start gets
// the plan's two-second budget; slow work a module owns belongs in its own
// goroutine, so the frame is never delayed by a database scan or a network
// call.
func (a *App) startModules(ctx context.Context) {
	for _, module := range a.modules {
		mctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if err := module.Start(mctx); err != nil {
			a.logger.Warn("start module", "module", module.Name(), "err", err)
		}
		cancel()
	}
}

// stopModules runs Stop in reverse construction order under one five-second
// deadline. The conversation module is last to stop, which means it cancels
// running turns (writing turn.ended) before the rest of the app goes away.
func (a *App) stopModules() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := len(a.modules) - 1; i >= 0; i-- {
		if err := a.modules[i].Stop(ctx); err != nil {
			a.logger.Warn("stop module", "module", a.modules[i].Name(), "err", err)
		}
	}
}

// StartBackground starts what must follow the first frame: module Start,
// bundled extensions, the plugin host, MCP connections and the blob sweep.
func (a *App) StartBackground(ctx context.Context) {
	var cancel context.CancelFunc
	ctx, cancel = context.WithCancel(ctx)
	a.closing = cancel

	a.startModules(ctx)
	// Start may seed defaults and mark interrupted threads; refresh what the
	// first frame drew from the stores now that the modules are up.
	a.reloadAppearance()
	a.reloadModels()
	a.refreshUsageNew()
	a.reloadConvThreads()

	a.recoverChildren(ctx)
	for _, module := range a.bundledMods {
		_ = module.Start(ctx)
	}
	a.startPlugins(ctx)

	// Reclaim blobs nothing references once they are a day old. The delay keeps
	// a put that is about to be referenced out of the sweep.
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if a.blobs != nil {
					_, _ = a.blobs.GC(ctx, time.Now().Add(-24*time.Hour))
				}
			}
		}
	}()
}

// Close stops accepting work, cancels running turns, stops modules in reverse
// order under a deadline, then checkpoints and closes the database.
func (a *App) Close() {
	a.shuttingDown = true
	if a.closing != nil {
		a.closing()
	}
	a.closeChatSubscription()
	if a.shellPS != nil {
		_ = a.shellPS.Close()
	}
	a.stopModules()
	for i := len(a.bundledMods) - 1; i >= 0; i-- {
		_ = a.bundledMods[i].Stop(context.Background())
	}
	if a.agentTasks != nil {
		a.agentTasks.StopAll("")
	}
	a.closePlugins()
	if a.convBus != nil {
		a.convBus.Close()
	}
	if a.convDB != nil {
		_ = a.convDB.Close()
	}
	if a.uiDispatch != nil {
		a.uiDispatch.Stop()
	}
}
