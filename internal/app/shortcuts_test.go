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
