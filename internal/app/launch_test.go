package app

import (
	"context"
	"testing"

	"veylo/internal/contract"
	"veylo/internal/features/preferences"
	"veylo/internal/workbench/slot"
)

// TestLaunchArgsOpenADirectory checks plan 7.6's argument forwarding: a
// directory argument (from the first launch or a second instance) becomes the
// workspace of the new chat, and flags are ignored.
func TestLaunchArgsOpenADirectory(t *testing.T) {
	a := newTestApp(t)
	dir := t.TempDir()
	a.handleLaunchArgs([]string{"--some-flag", dir}, "")
	a.drainPendingChat()
	if a.defaultWorkspace() != dir {
		t.Fatalf("workspace = %q, want %q", a.defaultWorkspace(), dir)
	}
	if a.homeWorkspace != dir {
		t.Fatalf("home workspace = %q", a.homeWorkspace)
	}
	if a.router.Path() != "/chat" {
		t.Fatalf("route = %q", a.router.Path())
	}
}

// TestSlotPreferenceSettingReachesTheRegistry checks plan 4.8 rule 3 end to
// end: the advanced setting is read, and the slot registry applies the pick.
func TestSlotPreferenceSettingReachesTheRegistry(t *testing.T) {
	a := newTestApp(t)
	if err := a.settingsStore.SetUser(context.Background(), preferences.KeySlotPrefs, map[string]any{
		string(contract.SlotToolRenderer) + "/read": "plugin.x.read",
	}); err != nil {
		t.Fatalf("SetUser: %v", err)
	}
	a.preferencesChanged(preferences.KeySlotPrefs)
	list := []slot.Contribution{
		{ID: "builtin.read", Key: "read", Source: slot.Builtin},
		{ID: "plugin.x.read", Key: "read", Source: slot.Plugin},
	}
	got := a.slots.PickKeyed(contract.SlotToolRenderer, list, "read")
	if len(got) != 1 || got[0].ID != "plugin.x.read" {
		t.Fatalf("pick = %+v", got)
	}
}
