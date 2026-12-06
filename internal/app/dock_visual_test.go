package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/agent/llm"
	"poietica/internal/workbench/dock"
)

// TestDockScreenshots is a manual visual check: POIETICA_SHOTS=<dir> writes the
// conversation card with its auxiliary dock as PNGs. Skipped in normal runs.
func TestDockScreenshots(t *testing.T) {
	dir := os.Getenv("POIETICA_SHOTS")
	if dir == "" {
		t.Skip("POIETICA_SHOTS not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t)
	provider := &chatProvider{replies: []string{"## 说明\n\n这是回答的正文，用来量一量阅读列的宽度。"}}
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return provider, llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	a.homeWorkspace = "D:\\MyGo"
	a.router.Push("/chat")
	a.sendChat("分析 Go 构建 Agent 的生态短板")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if len(a.chatView.Projection.Messages) >= 2 && !a.chatView.Projection.Running {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	a.reloadConvThreads()
	if len(a.convThreads) == 0 {
		t.Fatal("no thread")
	}
	id := string(a.convThreads[0].ID)
	a.router.Push("/chat/" + id)

	shots := []struct {
		name string
		dock bool
		tab  dock.Kind
		full bool
	}{
		{"chat-plain", false, "", false},
		{"chat-dock-launcher", true, "", false},
		{"chat-dock-chat", true, dock.KindSideChat, false},
		{"chat-dock-files", true, dock.KindFiles, false},
		{"chat-dock-review", true, dock.KindReview, false},
		{"chat-dock-full", true, dock.KindTerminal, true},
	}
	// The same two looks in dark: the card, the strip and the launcher are
	// the only surfaces that changed, so the dark pass proves them too.
	// The launcher under the pointer: every row keeps its soft face at rest and
	// takes the stronger one on hover.
	a.dockState = dock.State{Open: true}
	hover := ui.NewTester(a.View(), 1600, 900)
	hover.Frame()
	if rect, ok := hover.Find("文件"); ok {
		hover.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
	}
	hover.Advance(200 * 1e6)
	hover.Frame()
	if img := hover.Image(); img != nil {
		f, err := os.Create(filepath.Join(dir, "chat-dock-hover.png"))
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
	}

	// The launcher after a real click: the entries have to open their panel on
	// the same frame, not only look like buttons.
	a.dockState = dock.State{Open: true}
	tt := ui.NewTester(a.View(), 1600, 900)
	tt.Frame()
	if err := tt.Click("文件"); err != nil {
		t.Logf("click launcher: %v", err)
	}
	tt.Advance(200 * 1e6)
	tt.Frame()
	if img := tt.Image(); img != nil {
		f, err := os.Create(filepath.Join(dir, "chat-dock-clicked.png"))
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
	}

	for _, shot := range shots {
		a.dockState = dock.State{Open: shot.dock, Active: shot.tab, Fullscreen: shot.full}
		if shot.dock && shot.tab != "" {
			a.dockState.Tabs = []dock.Kind{shot.tab}
		}
		tt := ui.NewTester(a.View(), 1600, 900)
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

	// A dark pass: the strip, the launcher and the card are the surfaces
	// that changed, so the dark appearance has to prove them too.
	dark := []struct {
		name string
		dock bool
		tab  dock.Kind
	}{
		{"dark-chat-plain", false, ""},
		{"dark-chat-dock", true, dock.KindSideChat},
		{"dark-chat-launcher", true, ""},
	}
	for _, shot := range dark {
		if err := a.settingsStore.SetUser(context.Background(), "appearance.theme", "dark"); err != nil {
			t.Fatal(err)
		}
		a.reloadAppearance()
		a.dockState = dock.State{Open: shot.dock, Active: shot.tab}
		if shot.dock && shot.tab != "" {
			a.dockState.Tabs = []dock.Kind{shot.tab}
		}
		tt := ui.NewTester(a.View(), 1600, 900)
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
