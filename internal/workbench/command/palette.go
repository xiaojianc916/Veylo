package command

import (
	"strings"

	"github.com/egoist/mygo/ui"
	icommand "github.com/egoist/mygo/ui/command"

	"veylo/internal/workbench/slot"
)

// PaletteItems converts the enabled commands into the palette's item shape.
// Disabled commands are omitted: one that cannot run in this context should not
// appear greyed out in a palette.
func (r *Registry) PaletteItems(ctx slot.Context) []icommand.Item {
	cmds := r.Available(ctx)
	out := make([]icommand.Item, 0, len(cmds))
	for _, c := range cmds {
		detail, keywords := c.Detail, c.Keywords
		if detail == "" {
			detail = c.Category
		}
		if keywords == "" {
			keywords = c.Category
		}
		item := icommand.Item{ID: c.ID, Title: c.Title, Detail: detail, Keywords: keywords}
		if len(c.Keys) > 0 {
			if mods, key, ok := parseAccelerator(c.Keys[0]); ok {
				item.Shortcut = icommand.Shortcut{Mods: mods, Key: key}
			}
		}
		out = append(out, item)
	}
	return out
}

// Palette shows the command palette; choose runs the chosen command after the
// palette closes, so a command that opens a dialog sees a closed palette.
//
// The items are given as a function: the palette reads them as it opens and as
// the query changes, so commands registered or disabled since the shell was
// mounted are shown.
func Palette(r *Registry, ctx slot.Context, st *icommand.State, choose func(Command)) {
	icommand.Palette(st, func() []icommand.Item { return r.PaletteItems(ctx) }, func(id string) {
		if cmd, ok := r.Lookup(id); ok {
			choose(cmd)
		}
	})
}

func parseAccelerator(accel string) (ui.Modifiers, ui.Key, bool) {
	var mods ui.Modifiers
	var key ui.Key
	found := false
	for _, part := range strings.Split(accel, "+") {
		part = strings.TrimSpace(part)
		switch strings.ToLower(part) {
		case "cmdorctrl", "mod", "cmd", "command":
			mods |= ui.Cmd
		case "ctrl", "control":
			mods |= ui.Ctrl
		case "shift":
			mods |= ui.Shift
		case "alt", "option":
			mods |= ui.Alt
		default:
			k, ok := keyFor(part)
			if !ok {
				return 0, 0, false
			}
			key, found = k, true
		}
	}
	return mods, key, found
}

func keyFor(token string) (ui.Key, bool) {
	upper := strings.ToUpper(strings.TrimSpace(token))
	if len(upper) == 1 {
		if upper[0] >= 'A' && upper[0] <= 'Z' {
			return letterKey(upper[0]), true
		}
		if upper[0] >= '0' && upper[0] <= '9' {
			return digitKey(upper[0]), true
		}
	}
	switch upper {
	case "ENTER", "RETURN":
		return ui.KeyEnter, true
	case "ESCAPE", "ESC":
		return ui.KeyEscape, true
	case "SPACE":
		return ui.KeySpace, true
	case "TAB":
		return ui.KeyTab, true
	case "BACKSPACE":
		return ui.KeyBackspace, true
	case "DELETE":
		return ui.KeyDelete, true
	case "UP":
		return ui.KeyUp, true
	case "DOWN":
		return ui.KeyDown, true
	case "LEFT":
		return ui.KeyLeft, true
	case "RIGHT":
		return ui.KeyRight, true
	case "COMMA":
		return ui.KeyComma, true
	case "PERIOD":
		return ui.KeyPeriod, true
	case "SLASH":
		return ui.KeySlash, true
	case "F1":
		return ui.KeyF1, true
	case "F2":
		return ui.KeyF2, true
	case "F3":
		return ui.KeyF3, true
	case "F4":
		return ui.KeyF4, true
	case "F5":
		return ui.KeyF5, true
	case "F6":
		return ui.KeyF6, true
	case "F7":
		return ui.KeyF7, true
	case "F8":
		return ui.KeyF8, true
	case "F9":
		return ui.KeyF9, true
	case "F10":
		return ui.KeyF10, true
	case "F11":
		return ui.KeyF11, true
	case "F12":
		return ui.KeyF12, true
	}
	return 0, false
}

func letterKey(c byte) ui.Key {
	keys := [26]ui.Key{
		ui.KeyA, ui.KeyB, ui.KeyC, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyG,
		ui.KeyH, ui.KeyI, ui.KeyJ, ui.KeyK, ui.KeyL, ui.KeyM, ui.KeyN,
		ui.KeyO, ui.KeyP, ui.KeyQ, ui.KeyR, ui.KeyS, ui.KeyT, ui.KeyU,
		ui.KeyV, ui.KeyW, ui.KeyX, ui.KeyY, ui.KeyZ,
	}
	return keys[c-'A']
}

func digitKey(c byte) ui.Key {
	keys := [10]ui.Key{
		ui.Key0, ui.Key1, ui.Key2, ui.Key3, ui.Key4,
		ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9,
	}
	return keys[c-'0']
}
