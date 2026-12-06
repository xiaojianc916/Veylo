package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"veylo/internal/base/secret"
	"veylo/internal/features/models"
)

func newTestApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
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
	if !tt.HasText("请求批准") || !tt.HasText("发送") {
		t.Fatalf("home texts = %q", tt.Texts())
	}

	a.router.Push("/settings/providers")
	tt.Frame()
	if !tt.HasText("配置模型端点") || !tt.HasText("添加模型") {
		t.Fatalf("providers texts = %q", tt.Texts())
	}

	a.router.Push("/settings/agent")
	tt.Frame()
	if !tt.HasText("循环") || !tt.HasText("系统提示词追加") {
		t.Fatalf("agent texts = %q", tt.Texts())
	}

	a.router.Push("/plugins")
	// The plugin list loads off the UI thread; pump frames until it lands.
	deadline := time.Now().Add(3 * time.Second)
	for !tt.HasText("未安装插件") && time.Now().Before(deadline) {
		tt.Frame()
		a.drainPendingChat()
		time.Sleep(5 * time.Millisecond)
	}
	if !tt.HasText("运行时插件从磁盘加载") || !tt.HasText("未安装插件") {
		t.Fatalf("plugins texts = %q", tt.Texts())
	}

	a.router.Push("/settings/proxy")
	tt.Frame()
	if !tt.HasText("还没有 WorkBuddy 账号。登录后，这里会显示套餐、积分和每日签到。") || !tt.HasText("启用内置反代") {
		t.Fatalf("proxy texts = %q", tt.Texts())
	}

	a.router.Push("/settings/usage")
	tt.Frame()
	if !tt.HasText("用量") {
		t.Fatalf("usage texts = %q", tt.Texts())
	}
}

func TestModelEffortFromComposer(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()
	if err := a.models.Save(ctx, models.Profile{
		ID: "reasoner", Name: "WorkBuddy · Reasoner", Family: "openai-chat",
		Model: "reasoner", ContextWindow: 1000, MaxOutput: 100,
		ReasoningLevels: []string{"none", "low", "high", "max"},
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := a.models.SetActive(ctx, "reasoner"); err != nil {
		t.Fatalf("SetActive: %v", err)
	}
	a.reloadModels()
	if got := a.modelBand(); got != "High" {
		t.Fatalf("band = %q", got)
	}
	a.setModelEffort("max")
	if got := a.modelBand(); got != "Max" {
		t.Fatalf("band after pick = %q", got)
	}
	deadline := time.Now().Add(3 * time.Second)
	for a.models.EffectiveEffortCached("reasoner") != "max" && time.Now().Before(deadline) {
		a.drainPendingChat()
		time.Sleep(5 * time.Millisecond)
	}
	profile, err := a.models.Profile(ctx, "reasoner")
	if err != nil || profile.DefaultReasoning != "max" {
		t.Fatalf("stored effort = %q, %v", profile.DefaultReasoning, err)
	}
	a.syncModelEffortIdx()
	if a.modelEffortIdx != 3 {
		t.Fatalf("rail index = %v", a.modelEffortIdx)
	}
}
