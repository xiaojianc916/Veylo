package app

func (a *App) wire() {
	a.initChat()
	a.initBundled()
	a.initShell()
}
