package app

import (
	"testing"
	"time"

	"veylo/internal/ui/uitest"

	"veylo/internal/agent/llm"
	"veylo/internal/contract"
	"veylo/internal/workbench/slot"
)

// TestDockTogglesFromTheConversationHeader checks the header's toggle: it is
// the only way back to the dock once the card is closed.
func TestDockTogglesFromTheConversationHeader(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/chat")
	a.syncShellState()
	if a.shellState.DockOpen {
		t.Fatal("dock should start closed")
	}
	a.toggleDock()
	if !a.shellState.DockOpen || !a.shellState.DockWanted {
		t.Fatal("toggle did not open the dock")
	}
	a.openDockPanel("workspace.dock.files")
	if got := a.shellState.DockTabs; len(got) != 1 || got[0] != "workspace.dock.files" {
		t.Fatalf("dock tabs = %v", got)
	}
	if a.shellState.ActiveDockTab != 0 {
		t.Fatalf("active tab = %d, want the files tab", a.shellState.ActiveDockTab)
	}
	a.toggleDock()
	if a.shellState.DockOpen || a.shellState.DockWanted {
		t.Fatal("the second toggle did not close the dock")
	}
}

// TestDockBelongsToTheConversation checks that the dock card is a conversation
// surface: no conversation, no card.
func TestDockBelongsToTheConversation(t *testing.T) {
	a := newTestApp(t)
	a.shellState.DockWanted = true
	a.router.Push("/settings/general")
	a.syncShellState()
	if a.shellState.DockOpen {
		t.Fatal("the dock should not show outside a conversation")
	}
	a.router.Push("/chat")
	a.syncShellState()
	if !a.shellState.DockOpen {
		t.Fatal("the dock should show on the conversation route")
	}
}

// TestSlotContextPublishesTheOwnedKeys checks plan 7.2: the owning modules
// publish workspace.isGit, composer.focused and dock.open, not just thread
// keys, so a contribution's When expression can read them.
func TestSlotContextPublishesTheOwnedKeys(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/chat")
	a.syncShellState()
	if got := a.slotContext().Get(contract.CtxDockOpen); got != "false" {
		t.Fatalf("dock.open = %q", got)
	}
	a.toggleDock()
	if got := a.slotContext().Get(contract.CtxDockOpen); got != "true" {
		t.Fatalf("dock.open after toggle = %q", got)
	}
	a.chat.View.ComposerFocused.Set(true)
	if got := a.slotContext().Get(contract.CtxComposerFocused); got != "true" {
		t.Fatalf("composer.focused = %q", got)
	}
	a.ws.View.IsGit.Set(true)
	if got := a.slotContext().Get(contract.CtxWorkspaceGit); got != "true" {
		t.Fatalf("workspace.isGit = %q", got)
	}
}

// TestDockPanelsComeFromTheSlotTable checks the panel list moved: the dock
// panels are contributions, and the plugin ones are added as plugins appear.
func TestDockPanelsComeFromTheSlotTable(t *testing.T) {
	a := newTestApp(t)
	var ids []string
	for _, panel := range a.slots.Contributions(contract.SlotDockPanel, a.slotContext()) {
		ids = append(ids, panel.ID)
	}
	for _, want := range []string{"conversation.dock.side-chat", "workspace.dock.files", "workspace.dock.review", "workspace.dock.terminal", "app.dock.browser"} {
		found := false
		for _, id := range ids {
			if id == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing dock contribution %s in %v", want, ids)
		}
	}
	for _, panel := range a.slots.Contributions(contract.SlotDockPanel, a.slotContext()) {
		if panel.Source == slot.Plugin {
			t.Fatalf("a fresh app has a plugin panel: %s", panel.ID)
		}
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
		if a.chat.View.Thread != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.chat.View.Thread == "" {
		t.Fatal("thread did not open")
	}
	// Let the first turn finish: while it runs the header swaps the stop and
	// send controls, so a click measured in one layout can miss in the next.
	turnDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(turnDeadline) {
		a.drainPendingChat()
		if !a.chat.View.Busy.Peek() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// The header's thread actions are filled by the frame that draws the
	// conversation, so build a frame (and a second, settled one) first.
	tt := uitest.New(t, a.View(), 1200, 800)
	tt.Frame()
	tt.Frame()
	if a.chat.View.OnToggleDock == nil {
		t.Fatal("opened thread has no dock toggle")
	}
	if a.chat.View.TitleMenuOpen == nil || a.chat.View.OnRename == nil {
		t.Fatal("opened thread has no title menu")
	}
	// The toggle is the only way in: it has to be clickable on the real frame.
	if err := tt.Click("切换辅助面板"); err != nil {
		t.Fatalf("Click toggle: %v", err)
	}
	// The click runs in this frame; the shell visibility follows in the next.
	tt.Frame()
	if !a.shellState.DockOpen {
		t.Fatal("clicking the header toggle did not open the dock")
	}
	// The same toggle, never remounted, closes the dock again.
	if err := tt.Click("切换辅助面板"); err != nil {
		t.Fatalf("Click toggle to close: %v", err)
	}
	tt.Frame()
	if a.shellState.DockOpen {
		t.Fatal("the header toggle did not close the dock")
	}
}

// TestDockLauncherOpensAPanel drives the shell's dock launcher: with no pane
// open the launcher offers every pane, and choosing one opens it as the first
// tab.
func TestDockLauncherOpensAPanel(t *testing.T) {
	a := newTestApp(t)
	a.shellState.DockWanted = true
	a.router.Push("/chat")
	a.syncShellState()
	tt := uitest.New(t, a.View(), 1400, 860)
	tt.Frame()
	if len(a.shellState.DockTabs) != 0 {
		t.Fatalf("dock opened with tabs: %v", a.shellState.DockTabs)
	}
	if !tt.HasText("文件") {
		t.Fatalf("launcher texts = %q", tt.Texts())
	}
	if err := tt.Click("文件"); err != nil {
		t.Fatalf("Click files launcher row: %v", err)
	}
	tt.Frame()
	if got := a.shellState.DockTabs; len(got) != 1 || got[0] != "workspace.dock.files" {
		t.Fatalf("dock tabs = %v", got)
	}
	if a.shellState.ActiveDockTab != 0 {
		t.Fatalf("active tab = %d, want the files pane", a.shellState.ActiveDockTab)
	}
}
