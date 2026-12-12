package view

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/egoist/mygo/i18n"
)

const (
	heatmapWeeks = 26
	heatmapDays  = heatmapWeeks * 7
)

type activityDay struct {
	date  string
	count int
}

type modelSeries struct {
	model string
	label string
	days  []activityDay
}

type overview struct {
	ready      bool
	tokens     int
	threads    int
	messages   int
	activeDays int
	streak     int
	topModel   string
	series     []modelSeries
	heat       []activityDay
}

func analyze(data PageData, span int, now time.Time) overview {
	var out overview
	out.ready = data.Ready
	if span <= 0 {
		span = 7
	}

	inWindow := make(map[string]bool, span)
	for index := span - 1; index >= 0; index-- {
		inWindow[dayKey(shiftDays(now, -index))] = true
	}

	daily := make(map[string]Day, len(data.Daily))
	active := make(map[string]bool, len(data.Daily))
	totalTokens := make(map[string]int, len(data.Daily))
	for _, day := range data.Daily {
		daily[day.Day] = day
		if day.Calls > 0 {
			active[day.Day] = true
		}
		totalTokens[day.Day] = day.Input + day.Output + day.CacheRead + day.CacheWrite
	}

	for day := range inWindow {
		row := daily[day]
		out.tokens += totalTokens[day]
		out.messages += row.Calls
		if row.Calls > 0 {
			out.activeDays++
		}
	}

	threads := make(map[string]bool)
	for _, entry := range data.ThreadDays {
		if inWindow[entry.Day] {
			threads[entry.Thread] = true
		}
	}
	out.threads = len(threads)

	out.streak = streakOf(active, now)

	modelTokens := make(map[string]int)
	for _, row := range data.ModelDays {
		if inWindow[row.Day] {
			modelTokens[row.Model] += row.Input + row.Output
		}
	}
	order := make([]string, 0, len(modelTokens))
	for model := range modelTokens {
		order = append(order, model)
	}
	sort.SliceStable(order, func(i, j int) bool {
		if modelTokens[order[i]] != modelTokens[order[j]] {
			return modelTokens[order[i]] > modelTokens[order[j]]
		}
		return order[i] < order[j]
	})
	for _, model := range order {
		ledger := make(map[string]int)
		for _, row := range data.ModelDays {
			if row.Model == model && inWindow[row.Day] {
				ledger[row.Day] += row.Input + row.Output
			}
		}
		out.series = append(out.series, modelSeries{
			model: model, label: model, days: spread(ledger, now, span),
		})
	}
	if len(out.series) > 0 {
		out.topModel = out.series[0].label
	}

	out.heat = spreadWeeks(totalTokens, now, heatmapWeeks)
	return out
}

func dayKey(at time.Time) string {
	year, month, day := at.Date()
	return fmt.Sprintf("%04d-%02d-%02d", year, int(month), day)
}

func dateOf(key string) time.Time {
	at, err := time.ParseInLocation("2006-01-02", key, time.Local)
	if err != nil {
		return time.Time{}
	}
	return at
}

func shiftDays(from time.Time, delta int) time.Time {
	year, month, day := from.Date()
	return time.Date(year, month, day+delta, 0, 0, 0, 0, from.Location())
}

func spread(amounts map[string]int, now time.Time, span int) []activityDay {
	days := make([]activityDay, 0, span)
	for index := span - 1; index >= 0; index-- {
		date := dayKey(shiftDays(now, -index))
		days = append(days, activityDay{date: date, count: amounts[date]})
	}
	return days
}

func spreadWeeks(amounts map[string]int, now time.Time, weeks int) []activityDay {
	end := shiftDays(now, 6-int(now.Weekday()))
	days := make([]activityDay, 0, weeks*7)
	for index := weeks*7 - 1; index >= 0; index-- {
		date := dayKey(shiftDays(end, -index))
		days = append(days, activityDay{date: date, count: amounts[date]})
	}
	return days
}

func busiestOf(days []activityDay) int {
	busiest := 0
	for _, day := range days {
		if day.count > busiest {
			busiest = day.count
		}
	}
	return busiest
}

func levelOf(count, busiest int) int {
	if count <= 0 || busiest <= 0 {
		return 0
	}
	level := (count*4 + busiest - 1) / busiest
	if level < 1 {
		return 1
	}
	if level > 4 {
		return 4
	}
	return level
}

func streakOf(active map[string]bool, now time.Time) int {
	offset := 0
	if !active[dayKey(now)] {
		offset = 1
	}
	length := 0
	for active[dayKey(shiftDays(now, -(offset+length)))] {
		length++
	}
	return length
}

func formatHeatDate(key string) string {
	return i18n.FormatDate(i18n.Locale(), dateOf(key), i18n.DateOptions{Skeleton: "MMMMd"})
}

func formatAxisDate(key string) string {
	return i18n.FormatDate(i18n.Locale(), dateOf(key), i18n.DateOptions{Skeleton: "Md"})
}

func formatTokens(n int) string {
	switch {
	case n < 1_000:
		return strconv.Itoa(n)
	case float64(n)/1_000 < 999.95:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%.2fM", float64(n)/1_000_000)
	}
}
