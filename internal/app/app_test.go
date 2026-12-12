package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"

	"veylo/internal/base/secret"
	"veylo/internal/features/models"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/uitest"
)

func TestComposerUsesTheConversationModelPicker(t *testing.T) {
	a := newTestApp(t)
	if got := a.composerToolbar(); len(got) != 0 {
		t.Fatalf("composer toolbar has %d contributions, want none", len(got))
	}
}

func TestRelativeTimeCountsWholeUnits(t *testing.T) {
	_ = newTestApp(t)
	for _, d := range []time.Duration{
		90 * time.Minute,
		25*time.Hour + 45*time.Minute,
		8*24*time.Hour + 5*time.Hour,
		40*24*time.Hour + 3*time.Hour,
	} {
		if got := relativeTime(time.Now().Add(-d)); got == "" || strings.Contains(got, ".") {
			t.Errorf("relativeTime(%v) = %q, want a whole unit", d, got)
		}
	}
}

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
	a.StartBackground(context.Background())
	return a
}

func TestSettingsPagesRender(t *testing.T) {
	a := newTestApp(t)
	tt := uitest.New(t, a.View(), 1220, 820)

	a.router.Push("/settings/agent")
	tt.Frame()
	if !tt.HasText("循环") || !tt.HasText("系统提示词追加") {
		t.Fatalf("agent texts = %q", tt.Texts())
	}

	a.router.Push("/plugins")
	deadline := time.Now().Add(3 * time.Second)
	for !tt.HasText("未安装插件") && time.Now().Before(deadline) {
		tt.Frame()
		a.drainPendingChat()
		time.Sleep(5 * time.Millisecond)
	}
	if !tt.HasText("插件") || !tt.HasText("未安装插件") {
		t.Fatalf("plugins texts = %q", tt.Texts())
	}

	a.router.Push("/settings/proxy")
	tt.Frame()
	if !tt.HasText("还没有 WorkBuddy 账号。登录后，这里会显示套餐、积分和每日签到。") || !tt.HasText("启用内置反代") {
		t.Fatalf("proxy texts = %q", tt.Texts())
	}
	uitest.Clean(t, tt)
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
}

func TestPagesDrawInTheFrameTheme(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()
	if err := a.models.Save(ctx, models.Profile{
		ID: "dark-row", Name: "Dark Row", Family: "openai-chat",
		Model: "dark-row", ContextWindow: 1000, MaxOutput: 100,
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	a.reloadModels()
	tt := uitest.New(t, a.View(), 1280, 820)

	before := theme.FallbackHits
	for _, route := range []string{"/settings/providers", "/settings/usage", "/plugins", "/", "/settings/providers"} {
		a.router.Push(route)
		for i := 0; i < 3; i++ {
			tt.Frame()
			a.drainPendingChat()
		}
	}
	if got := theme.FallbackHits; got != before {
		t.Fatalf("%d page regions drew the neutral fallback set", got-before)
	}
}

func TestUsagePageLoadsOnce(t *testing.T) {
	a := newTestApp(t)
	tt := uitest.New(t, a.View(), 1220, 820)

	a.router.Push("/settings/usage")
	deadline := time.Now().Add(5 * time.Second)
	for !a.usage.Loaded && time.Now().Before(deadline) {
		tt.Frame()
		a.drainPendingChat()
		time.Sleep(2 * time.Millisecond)
	}
	if !a.usage.Loaded {
		t.Fatal("usage never loaded")
	}
	for i := 0; i < 20; i++ {
		tt.Frame()
		if a.usage.Loading {
			t.Fatalf("frame %d asked for the summary again after it had loaded", i)
		}
		a.drainPendingChat()
	}
}

func TestStartupWithConfiguredModel(t *testing.T) {
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	dir := t.TempDir()
	opts := Options{DataDir: dir, Version: "test", Logger: logger, Keychain: secret.NewMemoryBackend()}

	first, err := New(opts)
	if err != nil {
		t.Fatalf("first New: %v", err)
	}
	ctx := context.Background()
	if err := first.models.Save(ctx, models.Profile{
		ID: "claude", Name: "Claude Sonnet", Family: "openai-chat",
		Model: "claude-x", ContextWindow: 1000, MaxOutput: 100,
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := first.models.SetActive(ctx, "claude"); err != nil {
		t.Fatalf("SetActive: %v", err)
	}
	first.Close()

	second, err := New(opts)
	if err != nil {
		t.Fatalf("reopen New: %v", err)
	}
	t.Cleanup(second.Close)
	if got := second.chat.View.ModelName.Peek(); got != "Claude Sonnet" {
		t.Fatalf("model label = %q", got)
	}
	tt := uitest.New(t, second.View(), 1200, 800)
	tt.Frame()
	if !tt.HasText("Claude Sonnet") {
		t.Fatalf("home missing the model label: %q", tt.Texts())
	}
}
