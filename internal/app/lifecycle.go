package app

import (
	"context"
	"time"
)

func (a *App) startModules(ctx context.Context) {
	for _, module := range a.modules {
		mctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if err := module.Start(mctx); err != nil {
			a.logger.Warn("start module", "module", module.Name(), "err", err)
		}
		cancel()
	}
}

func (a *App) stopModules() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := len(a.modules) - 1; i >= 0; i-- {
		if err := a.modules[i].Stop(ctx); err != nil {
			a.logger.Warn("stop module", "module", a.modules[i].Name(), "err", err)
		}
	}
}

func (a *App) StartBackground(ctx context.Context) {
	var cancel context.CancelFunc
	ctx, cancel = context.WithCancel(ctx)
	a.closing = cancel

	a.startModules(ctx)
	a.reloadAppearance()
	a.reloadModels()
	a.refreshUsageNew()
	a.reloadConvThreads()

	a.recoverChildren(ctx)
	for _, module := range a.bundledMods {
		_ = module.Start(ctx)
	}
	a.startPlugins(ctx)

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
