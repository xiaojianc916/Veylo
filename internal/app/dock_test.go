package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/agent"
	"poietica/internal/domain"
)

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if done() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestDockFileTreeAndPreview(t *testing.T) {
	a := newTestApp(t)
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "hello.txt"), []byte("hello from the dock"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "src", "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	thread, err := a.store.CreateThread(domain.Thread{Title: "Files", Workspace: ws})
	if err != nil {
		t.Fatal(err)
	}
	a.OpenThread(thread.ID, true)
	tt := ui.NewTester(a.View(), 1280, 820)

	a.openDock("files")
	waitFor(t, "file tree root", func() bool {
		tt.Frame()
		return tt.HasText("hello.txt") && tt.HasText("src")
	})

	a.openFileTab(filepath.Join(ws, "hello.txt"))
	waitFor(t, "file preview", func() bool {
		tt.Frame()
		return tt.HasText("hello from the dock")
	})
	if got, ok := a.activeTab(); !ok || got.Kind != "file" || got.Title != "hello.txt" {
		t.Fatalf("active tab = %+v", got)
	}
}

func TestDockTerminalRunsCommand(t *testing.T) {
	a := newTestApp(t)
	ws := t.TempDir()
	a.homeWorkspace = ws
	a.terminalCmd = "echo dock-ok"
	a.runTerminal(ws)
	waitFor(t, "terminal output", func() bool { return !a.terminalRunning })
	if !strings.Contains(a.terminalOut, "dock-ok") {
		t.Fatalf("terminal output = %q", a.terminalOut)
	}
}

func TestDockSideChatStreams(t *testing.T) {
	a := newTestApp(t)
	thread, err := a.store.CreateThread(domain.Thread{Title: "Main", Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a.OpenThread(thread.ID, true)
	a.openDock("chat")
	state := a.dock.Side[thread.ID]
	if state == nil || state.ThreadID == "" {
		t.Fatal("side chat thread was not created")
	}
	state.Draft = "hello from the side"
	a.sendSideChat(state)
	waitFor(t, "side run", func() bool { return !a.engine.Active(state.ThreadID) })
	a.reloadSideChat(state.ThreadID)
	if len(state.Messages) < 2 {
		t.Fatalf("side messages = %d", len(state.Messages))
	}
	joined := ""
	for _, message := range state.Messages {
		joined += message.Text() + "\n"
	}
	if !strings.Contains(joined, "hello from the side") {
		t.Fatalf("side transcript = %q", joined)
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

func TestDockStateIsPerThread(t *testing.T) {
	a := newTestApp(t)
	first, err := a.store.CreateThread(domain.Thread{Title: "First", Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.store.CreateThread(domain.Thread{Title: "Second", Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a.OpenThread(first.ID, true)
	a.openDock("files")
	if !a.dockVisible() {
		t.Fatal("dock did not open on the first thread")
	}
	a.OpenThread(second.ID, true)
	if a.dockVisible() {
		t.Fatal("dock leaked into the second thread")
	}
	a.OpenThread(first.ID, true)
	if !a.dockVisible() {
		t.Fatal("dock state was not restored on the first thread")
	}
}

func TestSettingsExtraPagesRender(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View(), 1280, 820)
	for _, page := range []struct {
		route string
		want  string
	}{
		{"/settings/archived", "没有已归档的对话"},
		{"/settings/grants", "权限来自工具契约"},
		{"/settings/storage", "本机数据"},
	} {
		a.router.Push(page.route)
		tt.Frame()
		if !tt.HasText(page.want) {
			t.Fatalf("%s missing %q: %q", page.route, page.want, tt.Texts())
		}
	}
}

func TestAllSettingsPagesRender(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View(), 1280, 820)
	a.router.Push("/settings/general")
	tt.Frame()
	for _, title := range []string{"模型角色", "记忆", "个性化", "技能", "MCP", "电脑控制", "反向代理"} {
		if !tt.HasText(title) {
			t.Fatalf("settings nav missing %q: %q", title, tt.Texts())
		}
	}
	for _, page := range []struct {
		route string
		want  string
	}{
		{"/settings/roles", "模型角色"},
		{"/settings/memory", "启用记忆"},
		{"/settings/persona", "个性化"},
		{"/settings/skills", "技能"},
		{"/settings/mcp", "poietica-automations"},
		{"/settings/capabilities", "电脑操控"},
		{"/settings/proxy", "反向代理"},
	} {
		a.router.Push(page.route)
		tt.Frame()
		if !tt.HasText(page.want) {
			t.Fatalf("%s missing %q: %q", page.route, page.want, tt.Texts())
		}
	}
}

func TestSkillDocumentSettingsPane(t *testing.T) {
	a := newTestApp(t)
	infos := a.plugins.List()
	if len(infos) == 0 {
		t.Fatal("no bundled plugins to use as skills")
	}
	a.router.Push("/settings/skills")
	tt := ui.NewTester(a.View(), 1280, 820)
	tt.Frame()
	a.openSkillDocument(infos[0])
	tt.Frame()
	if !a.settingsDockVisible() {
		t.Fatal("skill document dock did not open")
	}
	if !tt.HasText(infos[0].Name) || !tt.HasText("可手动调用，也可由模型调用") {
		t.Fatalf("skill document pane missing: %q", tt.Texts())
	}
	// Clicking the same skill again closes the pane.
	a.openSkillDocument(infos[0])
	tt.Frame()
	if a.settingsDockVisible() {
		t.Fatal("skill document dock did not close")
	}
}

func TestSubagentDockGroup(t *testing.T) {
	a := newTestApp(t)
	a.homeWorkspace = t.TempDir()
	a.homeDraft = "delegate a survey of the workspace"
	a.SendHome()
	var info agent.SubagentInfo
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		list := a.engine.Subagents(a.threadID)
		if len(list) > 0 {
			info = list[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if info.ID == "" {
		t.Fatal("subagent session was not created")
	}
	waitFor(t, "subagent finish", func() bool {
		return !a.engine.Active(a.threadID)
	})
	a.openDock("files")
	a.openSubagentTab(info.ID)
	tt := ui.NewTester(a.View(), 1280, 820)
	tt.Frame()
	if !tt.HasText(info.Title) {
		t.Fatalf("subagent tab missing: %q", tt.Texts())
	}
	if !tt.HasText("只读研究子代理") {
		t.Fatalf("subagent pane missing: %q", tt.Texts())
	}
	if !tt.HasText("已完成") {
		t.Fatalf("subagent status missing: %q", tt.Texts())
	}
}

func TestDockTerminalKeyboard(t *testing.T) {
	a := newTestApp(t)
	ws := t.TempDir()
	thread, err := a.store.CreateThread(domain.Thread{Title: "Terminal", Workspace: ws})
	if err != nil {
		t.Fatal(err)
	}
	a.OpenThread(thread.ID, true)
	tt := ui.NewTester(a.View(), 1280, 820)
	a.openDock("terminal")
	tt.Frame()
	if !tt.Focused("命令") {
		t.Fatalf("terminal input did not take focus")
	}
	tt.Type("echo keyboard-ok")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	waitFor(t, "terminal keyboard run", func() bool { return !a.terminalRunning })
	if !strings.Contains(a.terminalOut, "keyboard-ok") {
		t.Fatalf("terminal output = %q", a.terminalOut)
	}
	if set := a.dock.Sets[thread.ID]; set == nil || len(set.Tabs) == 0 {
		t.Fatal("terminal tab disappeared")
	}
}
