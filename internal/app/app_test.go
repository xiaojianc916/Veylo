package app

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/base/secret"
	"poietica/internal/domain"
)

func newTestApp(t *testing.T) *App {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(Options{DataDir: t.TempDir(), Version: "test", Logger: logger, Keychain: secret.NewMemoryBackend()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

func TestHomeAndSettingsRender(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View(), 1220, 820)
	if !tt.HasText("新建对话") || !tt.HasText("请求批准") || !tt.HasText("发送") {
		t.Fatalf("home texts = %q", tt.Texts())
	}
	if err := tt.Click("批准方式"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("完全访问") || !tt.HasText("计划模式") {
		t.Fatalf("posture popover = %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	a.router.Push("/settings/providers")
	tt.Frame()
	if !tt.HasText("模型") || !tt.HasText("模型设置") {
		t.Fatalf("providers texts = %q", tt.Texts())
	}

	a.router.Push("/settings/agent")
	tt.Frame()
	if !tt.HasText("循环与上下文") || !tt.HasText("工具") {
		t.Fatalf("agent texts = %q", tt.Texts())
	}

	a.router.Push("/plugins")
	tt.Frame()
	if !tt.HasText("运行时插件：从磁盘加载 JavaScript，无需重新编译") || !tt.HasText("Hello Panel") || !tt.HasText("Thread Stats") ||
		!tt.HasText("WorkBuddy 反向代理") || !tt.HasText("官方内置") {
		t.Fatalf("plugins texts = %q", tt.Texts())
	}

	a.router.Push("/plugins/panel/hello-panel/hello")
	tt.Frame()
	if !tt.HasText("Hello from a runtime plugin") || !tt.HasText("Save greeting") {
		t.Fatalf("panel texts = %q", tt.Texts())
	}

	a.router.Push("/usage")
	tt.Frame()
	if !tt.HasText("用量") {
		t.Fatalf("usage texts = %q", tt.Texts())
	}
}

func TestDemoConversationStreamsAndRunsTool(t *testing.T) {
	a := newTestApp(t)
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.homeWorkspace = ws
	a.homeDraft = "list files"
	a.SendHome()
	if a.threadID == "" {
		t.Fatal("thread was not created")
	}
	deadline := time.Now().Add(15 * time.Second)
	for a.Engine().Active(a.threadID) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if a.Engine().Active(a.threadID) {
		t.Fatal("demo run did not finish")
	}
	a.ReloadThread()
	tt := ui.NewTester(a.View(), 1220, 820)
	if !tt.HasText("列出目录") {
		t.Fatalf("tool card missing: %q", tt.Texts())
	}
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "Here is what is in the workspace") {
		t.Fatalf("demo reply missing: %q", joined)
	}
	if !strings.Contains(joined, "a.txt") {
		t.Fatalf("tool result missing: %q", joined)
	}
}

func TestThreadMarkdown(t *testing.T) {
	th := domain.Thread{Title: "Demo", Workspace: `C:\work`}
	msgs := []domain.Message{
		{Role: domain.RoleUser, Parts: []domain.Part{domain.TextPart("hello")}},
		{Role: domain.RoleAssistant, Parts: []domain.Part{
			domain.TextPart("hi"),
			domain.ToolCallPart(domain.ToolCall{Name: "read_file", Status: domain.ToolDone, Arguments: `{}`, Result: "x"}),
		}},
	}
	out := ThreadMarkdown(th, msgs)
	for _, want := range []string{"# Demo", "hello", "hi", "read_file"} {
		if !strings.Contains(out, want) {
			t.Fatalf("markdown missing %q: %s", want, out)
		}
	}
}

func TestAutomationsPageAndScheduler(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/automations")
	tt := ui.NewTester(a.View(), 1280, 820)
	if !tt.HasText("自动化") || !tt.HasText("还没有自动化") {
		t.Fatalf("automations texts = %q", tt.Texts())
	}
	ws := t.TempDir()
	au, err := a.Store().CreateAutomation(domain.Automation{
		Title: "Scheduled check", Prompt: "list files", Workspace: ws,
		Schedule: domain.ScheduleInterval, IntervalMinutes: 60, Enabled: true,
		NextRunAt: time.Now().Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	a.dispatchDueAutomations()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		got, err := a.Store().GetAutomation(au.ID)
		if err == nil && got.RunCount == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, err := a.Store().GetAutomation(au.ID)
	if err != nil || got.RunCount != 1 {
		t.Fatalf("automation run = %+v, %v", got, err)
	}
	threads, err := a.Store().ListThreads(domain.ThreadFilter{})
	if err != nil || len(threads) != 1 || threads[0].Title != "Scheduled check" {
		t.Fatalf("threads = %+v, %v", threads, err)
	}
	// Let the demo run finish so the app closes cleanly.
	for a.Engine().Active(threads[0].ID) {
		time.Sleep(20 * time.Millisecond)
	}
}
