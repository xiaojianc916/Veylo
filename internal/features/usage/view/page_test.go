package view_test

import (
	"os"
	"testing"
	"time"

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

func dayAt(offset int) string {
	return time.Now().AddDate(0, 0, offset).Format("2006-01-02")
}

func sample() view.PageData {
	today := dayAt(0)
	earlier := dayAt(-10)
	return view.PageData{
		Ready: true,
		Daily: []view.Day{
			{Day: today, Input: 1200, Output: 300, Calls: 2},
			{Day: earlier, Input: 1000, Calls: 1},
		},
		ModelDays: []view.ModelDay{
			{Day: today, Model: "gpt-x", Input: 1200, Output: 300},
		},
		ThreadDays: []view.ThreadDay{
			{Thread: "t1", Day: today},
			{Thread: "t2", Day: today},
			{Thread: "t1", Day: earlier},
		},
	}
}

func TestPageRendersOverviewHeatmapAndTrend(t *testing.T) {
	p := view.NewPage(sample())
	tt := uitest.New(t, p.View, 1000, 800)
	for _, want := range []string{
		"用量", "概览", "最近 7 天", "最近 30 天",
		"Token 用量", "对话数", "消息数量", "活跃天数", "连续天数", "最常用模型",
		"TOKEN 热力图 · 最近 26 周", "每日 TOKEN 趋势图", "较少", "较多",
		"1.5K", "gpt-x",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestPageWindowFollowsSegmentedControl(t *testing.T) {
	p := view.NewPage(sample())
	tt := uitest.New(t, p.View, 1000, 800)
	// The day ten days back is outside the default 7-day window.
	if tt.HasText("2.5K") {
		t.Fatalf("7-day window already counted the older day: %q", tt.Texts())
	}
	p.Span.Set(30)
	tt.Frame()
	for _, want := range []string{"2.5K", "3"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestPageEmptyStateKeepsTheFrame(t *testing.T) {
	p := view.NewPage(view.PageData{Ready: true})
	tt := uitest.New(t, p.View, 1000, 800)
	if !tt.HasText("—") {
		t.Fatalf("no placeholder for the busiest model: %q", tt.Texts())
	}
	if !tt.HasText("这一段还没有按模型的账。") {
		t.Fatalf("missing trend empty line: %q", tt.Texts())
	}
}

// TestPageFollowsData sets new data after mount and expects the readings to
// follow without remounting the page.
func TestPageFollowsData(t *testing.T) {
	p := view.NewPage(view.PageData{})
	tt := uitest.New(t, p.View, 1000, 800)
	if !tt.HasText("—") {
		t.Fatalf("loading page should show placeholders: %q", tt.Texts())
	}
	p.Data.Set(sample())
	tt.Frame()
	if !tt.HasText("1.5K") {
		t.Fatalf("readings did not follow the data: %q", tt.Texts())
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
	if !tt.HasText("今日 2.0K tokens") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	tokens.Set(contract.TokenUsage{InputTokens: 3000})
	tt.Frame()
	if !tt.HasText("今日 3.0K tokens") {
		t.Fatalf("badge did not follow: %q", tt.Texts())
	}
	if err := tt.Click("今日 3.0K tokens"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if !clicked {
		t.Fatal("badge did not open usage")
	}
}
