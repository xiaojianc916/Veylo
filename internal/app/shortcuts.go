package app

import (
	"context"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/base/setting"
	"veylo/internal/contract"
	"veylo/internal/features/preferences"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/slot"
)

// shortcutSpec is one rebindable user action. Default is an accelerator in the
// same form users type: modifiers joined by +, then one key. Command is the
// registry entry the binding belongs to, so the palette, the menu and the key
// handler all reach the same action.
type shortcutSpec struct {
	ID      string
	Command string
	Title   string
	Default string
}

func shortcutSpecs() []shortcutSpec {
	return []shortcutSpec{
		{ID: "palette", Command: "app.palette", Title: locales.WbCmdPaletteLabel(), Default: "CmdOrCtrl+K"},
		{ID: "sidebar", Command: "app.sidebar", Title: locales.WbCmdSidebarLabel(), Default: "CmdOrCtrl+Alt+B"},
		{ID: "new", Command: "app.new", Title: locales.WbNewChat(), Default: "CmdOrCtrl+N"},
		{ID: "terminal", Command: "app.terminal", Title: locales.WbCmdTerminalLabel(), Default: "CmdOrCtrl+`"},
		{ID: "terminal-alt", Command: "app.terminal", Title: locales.WbCmdTerminalLabel(), Default: "CmdOrCtrl+Shift+T"},
		{ID: "chat", Command: "app.chat", Title: locales.WbNewChat(), Default: "CmdOrCtrl+Alt+C"},
		{ID: "dock", Command: "app.toggle-dock", Title: locales.WbCmdToggleDock(), Default: "CmdOrCtrl+Shift+B"},
		{ID: "settings", Command: "app.settings", Title: locales.WbSettings(), Default: "CmdOrCtrl+,"},
	}
}

// loadShortcuts reads the user's bindings and fills the defaults.
func (a *App) loadShortcuts() {
	a.shortcuts = map[string]string{}
	for _, spec := range shortcutSpecs() {
		a.shortcuts[spec.ID] = spec.Default
	}
	if a.settingsStore == nil {
		return
	}
	value, err := a.settingsStore.Effective(context.Background(), setting.Workspace{}, preferences.KeyShortcuts)
	if err != nil {
		return
	}
	if m, ok := value.(map[string]any); ok {
		for id, raw := range m {
			if text, ok := raw.(string); ok && strings.TrimSpace(text) != "" {
				a.shortcuts[id] = strings.TrimSpace(text)
			}
		}
	}
}

// accelerator returns a binding for the native menu, with the default when the
// user has not changed it.
func (a *App) accelerator(id, fallback string) string {
	if accel := a.shortcuts[id]; accel != "" {
		return accel
	}
	return fallback
}

// shortcut binds one command to its keys; fn runs when they are pressed and
// no text field has the focus.
func (a *App) shortcut(id string, fn func()) {
	c := ui.Current()
	if c.FocusTakesText() && id != "palette" {
		return
	}
	accel := a.shortcuts[id]
	if accel == "" {
		for _, spec := range shortcutSpecs() {
			if spec.ID == id {
				accel = spec.Default
				break
			}
		}
	}
	mods, key, ok := parseAccelerator(accel)
	if !ok {
		return
	}
	ui.Shortcut(mods, key, fn)
}

// parseAccelerator reads "CmdOrCtrl+Shift+B" and the punctuation forms users
// type. It shares the vocabulary of the command palette.
func parseAccelerator(accel string) (ui.Modifiers, ui.Key, bool) {
	var mods ui.Modifiers
	text := strings.TrimSpace(accel)
	if text == "" {
		return 0, 0, false
	}
	parts := strings.Split(text, "+")
	for i, part := range parts {
		name := strings.ToLower(strings.TrimSpace(part))
		last := i == len(parts)-1
		if !last {
			switch name {
			case "cmd", "command", "meta":
				mods |= ui.Cmd
			case "ctrl", "control":
				mods |= ui.Ctrl
			case "cmdorctrl", "commandorcontrol":
				mods |= ui.Cmd
			case "alt", "option":
				mods |= ui.Alt
			case "shift":
				mods |= ui.Shift
			default:
				return 0, 0, false
			}
			continue
		}
		switch {
		case name == "`" || name == "backquote":
			return mods, ui.KeyBackquote, true
		case name == "," || name == "comma":
			return mods, ui.KeyComma, true
		case len(name) == 1:
			if key, ok := letterKey(name[0]); ok {
				return mods, key, true
			}
		}
		return 0, 0, false
	}
	return 0, 0, false
}

// shortcutConflicts reports the bindings used more than once.
func (a *App) shortcutConflicts() map[string]string {
	seen := map[string]string{}
	out := map[string]string{}
	for _, spec := range shortcutSpecs() {
		accel := strings.ToLower(a.shortcuts[spec.ID])
		if other, ok := seen[accel]; ok {
			out[spec.ID] = other
			out[other] = spec.ID
			continue
		}
		seen[accel] = spec.ID
	}
	return out
}

// shortcutsPage is the settings page: one row per command with its binding and
// a red mark when two commands share one.
func (a *App) shortcutsPage() {
	t := theme.T()
	conflicts := a.shortcutConflicts()
	scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill))
	scroll.Children(func() {
		ui.Column().Style(s.Width(s.Percent(100)), s.MaxWidth(720), s.Margin(0, s.AutoMargin), s.Padding(28, 32, 56, 32), s.Gap(t.Space.Px24)).Children(func() {
			ui.Column().Style(s.Gap(t.Space.Px2)).Children(func() {
				comp.Text(comp.TextProps{Text: locales.PrefPageShortcutsTitle(), Style: t.Text.PageTitle, Color: t.Color.Fg.Default})
				comp.Text(comp.TextProps{Text: locales.PrefShortcutsDesc(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			})
			pattern.SettingsSection(pattern.SettingsSectionProps{
				Title: locales.PrefShortcutsTitle(),
				Build: func() {
					for i, spec := range shortcutSpecs() {
						spec := spec
						if i > 0 {
							pattern.SettingsDivider()
						}
						pattern.SettingsRow(pattern.SettingsRowProps{
							Title: spec.Title,
							Description: func() string {
								if other := conflicts[spec.ID]; other != "" {
									return locales.PrefShortcutConflict() + ": " + other
								}
								return ""
							}(),
							Control: func() {
								text, exists := a.shortcutDrafts[spec.ID]
								if !exists {
									text = a.shortcuts[spec.ID]
								}
								draft := ui.NewSignal(text)
								comp.Input(comp.InputProps{
									Value: draft, Placeholder: spec.Default, A11yName: spec.Title,
								}).OnChange(func() {
									value := strings.TrimSpace(draft.Peek())
									a.shortcutDrafts[spec.ID] = value
									a.shortcuts[spec.ID] = value
									a.saveShortcuts()
								})
							},
						})
					}
				},
			})
		})
	})
}

// saveShortcuts persists the binding map; the global key handler reads
// a.shortcuts, so a change applies on the next frame.
func (a *App) saveShortcuts() {
	if a.settingsStore != nil {
		value := map[string]any{}
		for id, accel := range a.shortcuts {
			value[id] = accel
		}
		_ = a.settingsStore.SetUser(context.Background(), preferences.KeyShortcuts, value)
	}
	a.syncCommandKeys()
	a.invalidate()
}

// syncCommandKeys pushes the user's bindings into the command registry, so the
// palette hints, the accelerator table and its conflict list follow a rebind.
func (a *App) syncCommandKeys() {
	if a.cmdReg == nil {
		return
	}
	byCommand := map[string][]string{}
	for _, spec := range shortcutSpecs() {
		accel := strings.TrimSpace(a.shortcuts[spec.ID])
		if accel == "" {
			accel = spec.Default
		}
		byCommand[spec.Command] = append(byCommand[spec.Command], accel)
	}
	for id, keys := range byCommand {
		if err := a.cmdReg.SetKeys(id, keys); err != nil {
			a.logger.Warn("rebind command", "id", id, "err", err)
		}
	}
}

// registerShortcutPage adds the page to the settings slot.
func (a *App) registerShortcutPage() {
	if a.slots == nil {
		return
	}
	_ = a.slots.Add(slot.Contribution{
		ID: "app.settings.shortcuts", Slot: contract.SlotSettingsPage, Key: preferences.PageShortcuts,
		Title: locales.PrefPageShortcutsTitle(), Icon: "terminal",
		Group: contract.GroupSettingsApp, Rank: 25, Source: slot.Builtin,
		Render: func(_ slot.Context) ui.Element {
			a.shortcutsPage()
			return ui.Element{}
		},
	})
}

// letterKey maps a letter to mygo's key constant. The constants are platform
// values, not a contiguous range, so a table is the honest mapping.
func letterKey(r byte) (ui.Key, bool) {
	switch r {
	case 'a':
		return ui.KeyA, true
	case 'b':
		return ui.KeyB, true
	case 'c':
		return ui.KeyC, true
	case 'd':
		return ui.KeyD, true
	case 'e':
		return ui.KeyE, true
	case 'f':
		return ui.KeyF, true
	case 'g':
		return ui.KeyG, true
	case 'h':
		return ui.KeyH, true
	case 'i':
		return ui.KeyI, true
	case 'j':
		return ui.KeyJ, true
	case 'k':
		return ui.KeyK, true
	case 'l':
		return ui.KeyL, true
	case 'm':
		return ui.KeyM, true
	case 'n':
		return ui.KeyN, true
	case 'o':
		return ui.KeyO, true
	case 'p':
		return ui.KeyP, true
	case 'q':
		return ui.KeyQ, true
	case 'r':
		return ui.KeyR, true
	case 's':
		return ui.KeyS, true
	case 't':
		return ui.KeyT, true
	case 'u':
		return ui.KeyU, true
	case 'v':
		return ui.KeyV, true
	case 'w':
		return ui.KeyW, true
	case 'x':
		return ui.KeyX, true
	case 'y':
		return ui.KeyY, true
	case 'z':
		return ui.KeyZ, true
	}
	return 0, false
}
