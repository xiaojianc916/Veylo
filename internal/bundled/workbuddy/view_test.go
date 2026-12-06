package workbuddy

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"veylo/internal/base/db"
)

// TestMain pins the shipping language so the page's copy assertions stay
// meaningful: the extension's catalog follows the app's language.
func TestMain(m *testing.M) {
	_ = os.Setenv("MYGO_LOCALE", "zh-Hans")
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

func TestPageRendersAccountsAndProxy(t *testing.T) {
	dir := t.TempDir()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(dir, "veylo.db"), Migrations: Migrations(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	used, limit, runsOut := 826.42, 3771.0, 73.58
	accounts := []Account{
		{
			ID: "a1", Label: "稻黄草", UID: "u1", AuthType: AuthOAuth,
			Status: "ok", Plan: "",
			Usage: &Usage{
				Plan: stringPtr("Free plan"),
				Windows: []UsageWindow{{
					Name: "Total credits", Amount: &used, Limit: &limit, RunsOut: &runsOut,
					Display: stringPtr("2,944.58 / 3,771"),
				}},
			},
			Checkin:   &Checkin{Day: time.Now().Format("2006-01-02"), Outcome: CheckinClaimed, Credit: floatPtr(100)},
			CreatedAt: 1,
		},
		{
			ID: "a2", Label: "190****3861", UID: "u2", AuthType: AuthOAuth,
			Status: "ok",
			Usage: &Usage{
				Plan: stringPtr("Free plan"),
				Windows: []UsageWindow{{
					Name: "Total credits", Amount: floatPtr(3812), Limit: floatPtr(5228),
					RunsOut: floatPtr(58.91), Display: stringPtr("1,416 / 5,228"),
				}},
			},
			CreatedAt: 2,
		},
	}
	raw, _ := json.Marshal(accounts)
	for key, value := range map[string]string{
		"accounts": string(raw), "proxy_enabled": "1", "auto_checkin": "1",
		"preferred_account_id": "a2", "provider_registered": "1",
	} {
		if _, err := h.DB.Write().ExecContext(context.Background(),
			`INSERT INTO workbuddy_state (key, value) VALUES (?, ?)`, key, value); err != nil {
			t.Fatal(err)
		}
	}
	module := NewModule(Deps{DB: h.DB}, UIDeps{})
	page := func(c *ui.Context) { module.UI.Page(c, "proxy") }
	tt := ui.NewTester(page, 1280, 820)
	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"反向代理", "账号", "刷新积分", "稻黄草", "190****3861", "Free plan",
		"Total credits · 2,944.58 / 3,771", "73.58 积分即将到期",
		"今日已签到 +100", "添加 WorkBuddy 账号",
		"反代", "启用内置反代", "本地端点", "模型服务商", "已注册为模型服务商", "每日自动签到",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("page missing %q:\n%s", want, joined)
		}
	}
}

func TestPageIgnoresOtherSections(t *testing.T) {
	dir := t.TempDir()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(dir, "veylo.db"), Migrations: Migrations(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	module := NewModule(Deps{DB: h.DB}, UIDeps{})
	page := func(c *ui.Context) {
		if module.UI.Page(c, "general") {
			t.Error("page claimed another section")
		}
	}
	ui.NewTester(page, 800, 600)
}
