package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/agent/llm"
	"poietica/internal/workbench/dock"
)

// TestDockTogglesFromTheConversationHeader checks the header's toggle: it is
// the only way back to the dock once the card is closed.
func TestDockTogglesFromTheConversationHeader(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/chat")
	if a.dockOpen() {
		t.Fatal("dock should start closed")
	}
	a.toggleDock()
	if !a.dockState.Open {
		t.Fatal("toggle did not open the dock")
	}
	a.dockState.Tabs = nil
	a.openDockPanel("aux.files")
	if a.dockState.Active != "aux.files" || len(a.dockState.Tabs) != 1 {
		t.Fatalf("state = %+v", a.dockState)
	}
	a.openDockPanel("aux.files")
	if len(a.dockState.Tabs) != 1 {
		t.Fatalf("reopening the same panel duplicated the tab: %+v", a.dockState.Tabs)
	}
	a.closeDockPanel("aux.files")
	if a.dockState.Open || len(a.dockState.Tabs) != 0 {
		t.Fatalf("closing the last tab left the dock open: %+v", a.dockState)
	}
}

// TestDockBelongsToTheConversation checks that the dock card is a conversation
// surface: no conversation, no card.
func TestDockBelongsToTheConversation(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/settings/general")
	a.dockState.Open = true
	if a.dockOpen() {
		t.Fatal("the dock should not show outside a conversation")
	}
	a.router.Push("/chat")
	if !a.dockOpen() {
		t.Fatal("the dock should show on the conversation route")
	}
}

// TestOpenedThreadKeepsTheHeaderControls guards a regression: opening a thread
// rebuilt the view state and dropped the header's callbacks, so the dock
// toggle and the title chevron disappeared on every conversation.
func TestOpenedThreadKeepsTheHeaderControls(t *testing.T) {
	a := newTestApp(t)
	provider := &chatProvider{replies: []string{"ok"}}
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return provider, llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	a.router.Push("/chat")
	a.homeWorkspace = "D:\\MyGo"
	a.sendChat("hello dock")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if a.chatView.Thread != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.chatView.Thread == "" {
		t.Fatal("thread did not open")
	}
	// The header's thread actions are filled by the frame that draws the
	// conversation, so build one frame first.
	tt := ui.NewTester(a.View(), 1200, 800)
	tt.Frame()
	if a.chatView.OnToggleDock == nil {
		t.Fatal("opened thread has no dock toggle")
	}
	if a.chatView.TitleMenuOpen == nil || a.chatView.OnRename == nil {
		t.Fatal("opened thread has no title menu")
	}
	// The toggle is the only way in: it has to be clickable on the real frame.
	if err := tt.Click("切换辅助面板"); err != nil {
		t.Fatalf("Click toggle: %v", err)
	}
	if !a.dockState.Open {
		t.Fatal("clicking the header toggle did not open the dock")
	}
}

// TestLauncherClickOpensAPanelOnTheFrame guards the second regression: the
// dock copied its state per frame and wrote the copy back at the end, so a
// click made while the frame built (a launcher entry) was undone before it
// could draw. Every entry looked dead.
func TestLauncherClickOpensAPanelOnTheFrame(t *testing.T) {
	a := newTestApp(t)
	provider := &chatProvider{replies: []string{"ok"}}
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return provider, llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	a.router.Push("/chat")
	a.homeWorkspace = "D:\\MyGo"
	a.sendChat("hello launcher")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.drainPendingChat()
		if a.chatView.Thread != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.chatView.Thread == "" {
		t.Fatal("thread did not open")
	}
	a.dockState = dock.State{Open: true}
	tt := ui.NewTester(a.View(), 1400, 860)
	tt.Frame()
	if !tt.HasText("文件") {
		t.Fatalf("launcher texts = %q", tt.Texts())
	}
	if err := tt.Click("文件"); err != nil {
		t.Fatalf("Click launcher row: %v", err)
	}
	tt.Frame()
	if a.dockState.Active != dock.KindFiles {
		t.Fatalf("active = %q, state %+v", a.dockState.Active, a.dockState)
	}
	if len(a.dockState.Tabs) != 1 || a.dockState.Tabs[0] != dock.KindFiles {
		t.Fatalf("tabs = %+v", a.dockState.Tabs)
	}
}
