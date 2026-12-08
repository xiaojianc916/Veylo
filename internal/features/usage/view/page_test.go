package view_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	
	"veylo/internal/ui/uitest"

	"veylo/internal/contract"
	"veylo/internal/features/usage/view"
)

func TestMain(m *testing.M) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	os.Exit(m.Run())
}

func TestPageRendersTotalsAndTables(t *testing.T) {
	p := view.NewPage(view.PageData{
		Input: 1200, Output: 340, Calls: 5, Days: 30, Cost: 0.42,
		Daily:  []view.Day{{Label: "2026-12-06", Input: 1200, Output: 340, Calls: 5, Cost: 0.42}},
		Models: []view.Model{{Name: "gpt-x", Input: 1200, Output: 340, Calls: 5, Cost: 0.42}},
	})
	tt := uitest.New(t, p.View, 1000, 800)
	for _, want := range []string{"用量", "1.2k", "340", "2026-12-06", "gpt-x", "按模型", "按日期"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestPageEmptyState(t *testing.T) {
	p := view.NewPage(view.PageData{Days: 30})
	tt := uitest.New(t, p.View, 1000, 800)
	if !tt.HasText("暂无用量") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

// TestPageFollowsData sets new data after mount and expects the tables to
// follow without remounting the page.
func TestPageFollowsData(t *testing.T) {
	p := view.NewPage(view.PageData{Days: 30})
	tt := uitest.New(t, p.View, 1000, 800)
	if !tt.HasText("暂无用量") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	p.Data.Set(view.PageData{
		Input: 10, Calls: 1, Days: 30,
		Daily: []view.Day{{Label: "2026-12-07", Input: 10, Calls: 1}},
	})
	tt.Frame()
	if tt.HasText("暂无用量") {
		t.Fatalf("empty state still shows: %q", tt.Texts())
	}
	if !tt.HasText("2026-12-07") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

func TestStatusBadgeShowsTodayAndOpens(t *testing.T) {
	clicked := false
	tokens := ui.NewSignal(contract.TokenUsage{InputTokens: 1500, OutputTokens: 500})
	b := &view.StatusBadge{
		Tokens:  tokens,
		OnClick: func() { clicked = true },
	}
	tt := uitest.New(t, func() { b.View() }, 400, 100)
	if !tt.HasText("今日 2.0k tokens") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	tokens.Set(contract.TokenUsage{InputTokens: 3000})
	tt.Frame()
	if !tt.HasText("今日 3.0k tokens") {
		t.Fatalf("badge did not follow: %q", tt.Texts())
	}
	if err := tt.Click("今日 3.0k tokens"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if !clicked {
		t.Fatal("badge did not open usage")
	}
}
