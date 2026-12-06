package app

import (
	"context"
	"encoding/json"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/base/db"
	"poietica/internal/features/models"
	"poietica/internal/workbuddy"
)

func TestWorkBuddyPageRendersAccountsAndProxy(t *testing.T) {
	dir := t.TempDir()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path: filepath.Join(dir, "poietica.db"), Migrations: workbuddy.Migrations(),
	})
	if err != nil {
		t.Fatal(err)
	}
	used, limit, runsOut := 826.42, 3771.0, 73.58
	accounts := []workbuddy.Account{
		{
			ID: "a1", Label: "稻黄草", UID: "u1", AuthType: workbuddy.AuthOAuth,
			Status: "ok", Plan: "",
			Usage: &workbuddy.Usage{
				Plan: wbStringPtr("Free plan"),
				Windows: []workbuddy.UsageWindow{{
					Name: "Total credits", Amount: &used, Limit: &limit, RunsOut: &runsOut,
					Display: wbStringPtr("2,944.58 / 3,771"),
				}},
			},
			Checkin:   &workbuddy.Checkin{Day: timeToday(), Outcome: workbuddy.CheckinClaimed, Credit: float64Ptr(100)},
			CreatedAt: 1,
		},
		{
			ID: "a2", Label: "190****3861", UID: "u2", AuthType: workbuddy.AuthOAuth,
			Status: "ok",
			Usage: &workbuddy.Usage{
				Plan: wbStringPtr("Free plan"),
				Windows: []workbuddy.UsageWindow{{
					Name: "Total credits", Amount: float64Ptr(3812), Limit: float64Ptr(5228),
					RunsOut: float64Ptr(58.91), Display: wbStringPtr("1,416 / 5,228"),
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
	_ = h.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(Options{DataDir: dir, Version: "test", Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	a.router.Push("/settings/proxy")
	tt := ui.NewTester(a.View(), 1280, 820)
	tt.Advance(200 * 1e6)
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
	if img := tt.Image(); img != nil {
		f, err := os.Create(filepath.Join(os.TempDir(), "workbuddy-page.png"))
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
	}
}

func TestRegisterWorkBuddyModels(t *testing.T) {
	a := newTestApp(t)
	active := a.modelActiveID
	base := "http://127.0.0.1:5000/p/secret/v1"
	if err := a.registerWorkBuddyModels(base, []workbuddy.Model{
		{ID: "glm-5.3", Name: "GLM-5.3"},
		{ID: "deepseek-v4.1-flash", Name: "DeepSeek-V4.1-Flash"},
	}); err != nil {
		t.Fatal(err)
	}
	a.reloadModels()
	var wb []models.Profile
	for _, p := range a.modelProfiles {
		if strings.HasPrefix(p.Name, "WorkBuddy · ") {
			wb = append(wb, p)
		}
	}
	if len(wb) != 2 || len(a.wbTrackedProfiles()) != 2 {
		t.Fatalf("profiles = %+v tracked=%v", wb, a.wbTrackedProfiles())
	}
	found := false
	for _, profile := range wb {
		if profile.Model == "glm-5.3" && profile.BaseURL == base && profile.Family == "openai-chat" {
			found = true
		}
	}
	if !found {
		t.Fatalf("profiles = %+v", wb)
	}
	if a.modelActiveID != active {
		t.Fatalf("registration changed the active profile: %s -> %s", active, a.modelActiveID)
	}

	// A second start updates the same rows instead of adding a duplicate set.
	next := "http://127.0.0.1:5001/p/other/v1"
	if err := a.registerWorkBuddyModels(next, []workbuddy.Model{{ID: "glm-5.3", Name: "GLM-5.3"}}); err != nil {
		t.Fatal(err)
	}
	a.reloadModels()
	wb = nil
	for _, p := range a.modelProfiles {
		if strings.HasPrefix(p.Name, "WorkBuddy · ") {
			wb = append(wb, p)
		}
	}
	if len(wb) != 1 || wb[0].BaseURL != next || wb[0].ID == "" {
		t.Fatalf("after re-register = %+v", wb)
	}

	if err := a.removeWorkBuddyModels(); err != nil {
		t.Fatal(err)
	}
	a.reloadModels()
	for _, p := range a.modelProfiles {
		if strings.HasPrefix(p.Name, "WorkBuddy · ") {
			t.Fatalf("profile left after remove: %+v", p)
		}
	}
}

func float64Ptr(f float64) *float64 { return &f }

func wbStringPtr(s string) *string { return &s }

func timeToday() string { return time.Now().Format("2006-01-02") }
