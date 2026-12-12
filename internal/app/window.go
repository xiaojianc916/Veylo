package app

import (
	"github.com/egoist/mygo"
)

func (a *App) FocusWindow() {
	if a.win == nil {
		return
	}
	a.win.Show()
	a.win.Restore()
	a.win.Focus()
}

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
