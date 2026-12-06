package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestShellScreenshots is a manual visual check: POIETICA_SHOTS=<dir> writes
// the shell's main surfaces as PNGs. It is skipped in normal runs.
func TestShellScreenshots(t *testing.T) {
	dir := os.Getenv("POIETICA_SHOTS")
	if dir == "" {
		t.Skip("POIETICA_SHOTS not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t)
	// The home composer's shelf shows a project and its branch; point it at
	// this repository so the shot has both.
	a.homeWorkspace = "D:\\MyGo"
	a.homeBranch = "main"
	shots := []struct {
		name, route string
	}{
		{"home", "/chat"},
		{"settings", "/settings/general"},
		{"proxy", "/settings/proxy"},
		{"usage", "/settings/usage"},
		{"dark-home", "/chat"},
		{"dark-models", "/chat"},
	}
	for _, shot := range shots {
		if shot.name == "dark-home" || shot.name == "dark-models" {
			if err := a.settingsStore.SetUser(context.Background(), "appearance.theme", "dark"); err != nil {
				t.Fatal(err)
			}
			a.reloadAppearance()
		}
		if shot.name == "dark-models" {
			a.modelMenuOpen = true
		}
		a.router.Push(shot.route)
		tt := ui.NewTester(a.View(), 1280, 820)
		tt.Advance(200 * 1e6)
		tt.Frame()
		img := tt.Image()
		if img == nil {
			t.Fatalf("%s: no image", shot.name)
		}
		f, err := os.Create(filepath.Join(dir, shot.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
}
