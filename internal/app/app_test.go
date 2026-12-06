package app

import (
	"io"
	"log/slog"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"poietica/internal/base/secret"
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
	tt.Frame()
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
