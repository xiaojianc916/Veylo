package app

import (
	"github.com/egoist/mygo"
)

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

// refreshPixelScale records the scale of the display holding the window, so a
// border can be one device pixel wide on any monitor. It runs at attach and
// whenever the window moves or resizes.
func (a *App) refreshPixelScale() {
	if a.win == nil {
		return
	}
	x, y := a.win.Position()
	w, h := a.win.Size()
	d := mygo.Screen.DisplayNearestPoint(mygo.Point{X: x + w/2, Y: y + h/2})
	if d.ScaleFactor > 0 {
		a.pixelScale = float32(d.ScaleFactor)
	}
}
