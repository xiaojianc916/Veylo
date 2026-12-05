package app

// FocusWindow brings the main window to the front, which is what a second
// launch does: its arguments were already forwarded and the user's intent was
// to reach the running instance.
func (a *App) FocusWindow() {
	if a.win == nil {
		return
	}
	a.win.Show()
	a.win.Restore()
	a.win.Focus()
}
