package app

// The explicit wiring of the application. There is no reflection, no service
// locator and no global: this file names every piece in the order plan 3.5
// requires, and initChat/initBundled/initShell do the constructing.
//
//  1. paths, logging and secrets are built by New before this
//  2. the database opens and per-module migrations run (initChat)
//  3. base services (setting, bus, blob) are constructed (initChat)
//  4. feature repos, then the agent runtime (initChat, Spawner)
//  5. the plugin host scans manifests without executing code (initChat)
//  6. features and bundled extensions Contribute; the static registry freezes
//  7. the window frame is built (initShell)
//  8. the first frame draws, then StartBackground calls Start
//  9. shutdown runs Stop in reverse order (lifecycle.go)
func (a *App) wire() {
	a.initChat()
	a.initBundled()
	a.initShell()
}
