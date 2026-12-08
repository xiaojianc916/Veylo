package app

import (
	"testing"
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
