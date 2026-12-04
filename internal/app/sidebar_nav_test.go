package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"poietica/internal/domain"
)

func TestSidebarClickOpensThreadAndDock(t *testing.T) {
	a := newTestApp(t)
	thread, err := a.store.CreateThread(domain.Thread{Title: "Sidebar target", Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a.ReloadThreads()
	tt := ui.NewTester(a.View(), 1280, 820)
	if err := tt.Click("Sidebar target"); err != nil {
		t.Fatalf("click sidebar row: %v", err)
	}
	tt.Frame()
	if a.threadID != thread.ID {
		t.Fatalf("thread did not open: threadID=%q want %q", a.threadID, thread.ID)
	}

	a.toggleDock()
	tt.Frame()
	if !a.dockVisible() {
		t.Fatal("dock did not open")
	}
	if !tt.HasText("辅助对话") || !tt.HasText("浏览工作区文件") {
		t.Fatalf("dock launcher missing: %q", tt.Texts())
	}

	a.openDock("files")
	tt.Frame()
	if !tt.HasText("筛选文件") {
		t.Fatalf("files pane missing: %q", tt.Texts())
	}

	a.openDock("terminal")
	tt.Frame()
	if !tt.HasText("命令输出") {
		t.Fatalf("terminal pane missing: %q", tt.Texts())
	}

	a.openDock("chat")
	tt.Frame()
	if side := a.dock.Side[thread.ID]; side == nil || side.ThreadID == "" {
		t.Fatalf("side chat pane missing: %q", tt.Texts())
	}
	side := a.dock.Side[thread.ID]
	if side == nil || side.ThreadID == "" {
		t.Fatal("side thread was not created")
	}
	visible, err := a.store.ListThreads(domain.ThreadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range visible {
		if item.Side {
			t.Fatalf("side thread %q leaked into the sidebar listing", item.ID)
		}
	}
}
