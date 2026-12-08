package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestParseAccelerator(t *testing.T) {
	mods, key, ok := parseAccelerator("CmdOrCtrl+Shift+B")
	if !ok || mods&ui.Cmd == 0 || mods&ui.Shift == 0 || key != ui.KeyB {
		t.Fatalf("parsed mods=%v key=%v ok=%v", mods, key, ok)
	}
	_, key, ok = parseAccelerator("CmdOrCtrl+`")
	if !ok || key != ui.KeyBackquote {
		t.Fatalf("backquote key=%v ok=%v", key, ok)
	}
	if _, _, ok := parseAccelerator("Hyper+Q"); ok {
		t.Fatal("unknown modifier accepted")
	}
}

func TestShortcutConflicts(t *testing.T) {
	a := &App{shortcuts: map[string]string{
		"palette": "CmdOrCtrl+K", "new": "CmdOrCtrl+K", "dock": "CmdOrCtrl+Shift+B",
	}}
	conflicts := a.shortcutConflicts()
	if conflicts["palette"] != "new" || conflicts["new"] != "palette" {
		t.Fatalf("conflicts = %v", conflicts)
	}
	if _, ok := conflicts["dock"]; ok {
		t.Fatalf("dock reported a conflict: %v", conflicts)
	}
}

// TestShortcutRebindReachesTheRegistry checks plan 7.2: the shortcut table and
// the command registry are one set of bindings, so a rebind shows up in the
// palette's accelerator hint and in conflict detection.
func TestShortcutRebindReachesTheRegistry(t *testing.T) {
	a := newTestApp(t)
	a.shortcuts["settings"] = "CmdOrCtrl+Alt+S"
	a.syncCommandKeys()
	cmd, ok := a.cmdReg.Lookup("app.settings")
	if !ok {
		t.Fatal("app.settings is not registered")
	}
	if len(cmd.Keys) != 1 || cmd.Keys[0] != "CmdOrCtrl+Alt+S" {
		t.Fatalf("command keys = %v", cmd.Keys)
	}
	if _, ok := a.cmdReg.ForAccelerator("CmdOrCtrl+Alt+S"); !ok {
		t.Fatal("rebound accelerator is not in the registry")
	}
	// Two actions on one binding are reported, not silently ordered.
	a.shortcuts["dock"] = "CmdOrCtrl+Alt+S"
	a.syncCommandKeys()
	if got := a.cmdReg.Conflicts(); len(got) == 0 {
		t.Fatal("registry does not report the conflict")
	}
}
