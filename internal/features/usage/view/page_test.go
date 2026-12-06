package view_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"poietica/internal/contract"
	"poietica/internal/features/usage/view"
)

func TestMain(m *testing.M) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

func TestPageRendersTotalsAndTables(t *testing.T) {
	p := &view.Page{Data: view.PageData{
		Input: 1200, Output: 340, Calls: 5, Days: 30, Cost: 0.42,
		Daily:  []view.Day{{Label: "2026-12-06", Input: 1200, Output: 340, Calls: 5, Cost: 0.42}},
		Models: []view.Model{{Name: "gpt-x", Input: 1200, Output: 340, Calls: 5, Cost: 0.42}},
	}}
	tt := ui.NewTester(func(c *ui.Context) { p.View(c) }, 1000, 800)
	for _, want := range []string{"用量", "1.2k", "340", "2026-12-06", "gpt-x", "按模型", "按日期"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestPageEmptyState(t *testing.T) {
	p := &view.Page{Data: view.PageData{Days: 30}}
	tt := ui.NewTester(func(c *ui.Context) { p.View(c) }, 1000, 800)
	if !tt.HasText("暂无用量") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

func TestStatusBadgeShowsTodayAndOpens(t *testing.T) {
	clicked := false
	b := &view.StatusBadge{
		Tokens:  contract.TokenUsage{InputTokens: 1500, OutputTokens: 500},
		OnClick: func() { clicked = true },
	}
	tt := ui.NewTester(func(c *ui.Context) { b.View(c) }, 400, 100)
	if !tt.HasText("今日 2.0k tokens") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click("今日 2.0k tokens"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if !clicked {
		t.Fatal("badge did not open usage")
	}
}
