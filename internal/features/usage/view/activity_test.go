package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
)

func TestFormatTokens(t *testing.T) {
	cases := map[int]string{
		0: "0", 999: "999", 1000: "1.0K", 1500: "1.5K",
		92_800: "92.8K", 999_949: "999.9K", 999_950: "1.00M",
		1_300_000: "1.30M",
	}
	for n, want := range cases {
		if got := formatTokens(n); got != want {
			t.Errorf("formatTokens(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestFormatDates(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	if got := formatHeatDate("2026-12-09"); got != "12月9日" {
		t.Errorf("heat date = %q", got)
	}
	if got := formatAxisDate("2026-12-09"); got != "12/9" {
		t.Errorf("axis date = %q", got)
	}
}

func TestLevelOf(t *testing.T) {
	cases := []struct{ count, want int }{
		{0, 0}, {1, 1}, {25, 1}, {26, 2}, {50, 2},
		{51, 3}, {75, 3}, {76, 4}, {100, 4},
	}
	for _, c := range cases {
		if got := levelOf(c.count, 100); got != c.want {
			t.Errorf("levelOf(%d, 100) = %d, want %d", c.count, got, c.want)
		}
	}
	if got := levelOf(5, 0); got != 0 {
		t.Errorf("levelOf with no busiest = %d, want 0", got)
	}
}

// TestSpreadWeeks checks the calendar is whole weeks ending on this week's
// Saturday: 182 days, oldest first, with days after today left at zero.
func TestSpreadWeeks(t *testing.T) {
	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.Local) // a Wednesday
	days := spreadWeeks(map[string]int{"2026-12-09": 5}, now, heatmapWeeks)
	if len(days) != heatmapDays {
		t.Fatalf("len = %d", len(days))
	}
	if first, last := days[0].date, days[len(days)-1].date; first != "2026-06-14" || last != "2026-12-12" {
		t.Fatalf("range = %s..%s", first, last)
	}
	if days[len(days)-4].count != 5 {
		t.Fatalf("today's column = %+v", days[len(days)-4])
	}
}

func TestStreakOf(t *testing.T) {
	now := time.Date(2026, 12, 9, 9, 0, 0, 0, time.Local)
	active := map[string]bool{"2026-12-09": true, "2026-12-08": true, "2026-12-06": true}
	if got := streakOf(active, now); got != 2 {
		t.Fatalf("streak = %d, want 2", got)
	}
	delete(active, "2026-12-09")
	if got := streakOf(active, now); got != 1 {
		t.Fatalf("streak without today = %d, want 1", got)
	}
	if got := streakOf(map[string]bool{}, now); got != 0 {
		t.Fatalf("empty streak = %d", got)
	}
}

// TestAnalyzeWindow pins the readings' arithmetic: the Token figure and the
// heatmap count cache tokens, the trend's model series do not, and the window
// keeps older days out.
func TestAnalyzeWindow(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)
	data := PageData{
		Ready: true,
		Daily: []Day{
			{Day: "2026-12-09", Input: 100, Output: 50, CacheRead: 25, CacheWrite: 5, Calls: 2},
			{Day: "2026-11-20", Input: 1000, Output: 100, Calls: 1},
		},
		ModelDays: []ModelDay{
			{Day: "2026-12-09", Model: "b", Input: 100, Output: 50},
			{Day: "2026-12-09", Model: "a", Input: 40, Output: 20},
			{Day: "2026-11-20", Model: "a", Input: 1000, Output: 100},
		},
		ThreadDays: []ThreadDay{
			{Thread: "t1", Day: "2026-12-09"}, {Thread: "t1", Day: "2026-11-20"},
			{Thread: "t2", Day: "2026-12-09"},
		},
	}
	week := analyze(data, 7, now)
	if week.tokens != 180 || week.messages != 2 || week.activeDays != 1 || week.threads != 2 {
		t.Fatalf("week = %+v", week)
	}
	if week.streak != 1 || week.topModel != "b" {
		t.Fatalf("week = %+v", week)
	}
	if len(week.series) != 2 || week.series[0].days[len(week.series[0].days)-1].count != 150 {
		t.Fatalf("trend series = %+v", week.series)
	}
	if len(week.heat) != heatmapDays {
		t.Fatalf("heatmap days = %d", len(week.heat))
	}

	month := analyze(data, 30, now)
	if month.tokens != 1280 || month.messages != 3 || month.activeDays != 2 || month.threads != 2 {
		t.Fatalf("month = %+v", month)
	}
	if month.topModel != "a" {
		t.Fatalf("top model = %q, want a", month.topModel)
	}
}
