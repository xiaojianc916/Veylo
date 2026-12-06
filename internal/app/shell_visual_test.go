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
	tt := ui.NewTester(a.View(), 1280, 820)
	shots := []struct {
		name, route string
	}{
		{"home", "/chat"},
		{"settings", "/settings/general"},
		{"proxy", "/settings/proxy"},
		{"usage", "/usage"},
		{"dark-home", "/chat"},
	}
	for _, shot := range shots {
		if shot.name == "dark-home" {
			if err := a.settingsStore.SetUser(context.Background(), "appearance.theme", "dark"); err != nil {
				t.Fatal(err)
			}
			a.reloadAppearance()
		}
		a.router.Push(shot.route)
		tt.Advance(200 * 1e6)
		tt.Frame()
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
