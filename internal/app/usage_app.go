package app

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"poietica/internal/contract"
	usageview "poietica/internal/features/usage/view"
	"poietica/internal/ui/theme"
)

// modelPrices implements usage.PriceSource over the model profiles.
type modelPrices struct{ a *App }

// Price implements usage.PriceSource.
func (p modelPrices) Price(model string) (contract.Pricing, bool) {
	for _, profile := range p.a.modelProfiles {
		if profile.Model != model {
			continue
		}
		if profile.Pricing.InputPerMTok == 0 && profile.Pricing.OutputPerMTok == 0 {
			return contract.Pricing{}, false
		}
		return contract.Pricing{
			InputPerMTok: profile.Pricing.InputPerMTok, OutputPerMTok: profile.Pricing.OutputPerMTok,
			Currency: profile.Pricing.Currency,
		}, true
	}
	return contract.Pricing{}, false
}

// usageChanged is called by the usage module after a new turn is recorded.
func (a *App) usageChanged() {
	a.uiPost(a.refreshUsageNew)
}

// refreshUsageNew reloads the usage summary without blocking the UI.
func (a *App) refreshUsageNew() {
	if a.usageMod == nil || a.usageNewLoading {
		return
	}
	a.usageNewLoading = true
	go func() {
		sum, err := a.usageMod.Summary(context.Background(), 30)
		today, _ := a.usageMod.Today(context.Background())
		a.uiPost(func() {
			a.usageNewLoading = false
			if err != nil {
				a.logger.Warn("usage summary", "err", err)
				return
			}
			a.usageData = usageview.PageData{
				Input: sum.Input, Output: sum.Output, CacheRead: sum.CacheRead,
				CacheWrite: sum.CacheWrite, Calls: sum.Calls, Days: 30, Cost: sum.Cost,
			}
			for _, d := range sum.ByDay {
				a.usageData.Daily = append(a.usageData.Daily, usageview.Day{
					Label: d.Day, Input: d.Input, Output: d.Output,
					CacheRead: d.CacheRead, CacheWrite: d.CacheWrite, Calls: d.Calls, Cost: d.Cost,
				})
			}
			for _, m := range sum.ByModel {
				a.usageData.Models = append(a.usageData.Models, usageview.Model{
					Name: m.Model, Input: m.Input, Output: m.Output, Calls: m.Calls, Cost: m.Cost,
				})
			}
			a.usageToday = today
			a.usageNewLoaded = true
			a.invalidate()
		})
	}()
}

// usageNewPage renders the usage page from the new module.
func (a *App) usageNewPage(c *ui.Context) {
	if a.usageMod == nil {
		return
	}
	if !a.usageNewLoaded && !a.usageNewLoading {
		a.refreshUsageNew()
	}
	p := &usageview.Page{Data: a.usageData, OnRefresh: a.refreshUsageNew}
	if a.uiTheme != nil {
		res := a.uiTheme.Resolve(a.chatThemeInputs(c))
		theme.Enter(res)
		defer theme.Exit()
	}
	p.View(c)
}

// usageBadge is the shell footer's status indicator. It mirrors the
// shell.statusbar.item contribution until the workbench shell is wired.
func (a *App) usageBadge(c *ui.Context) {
	if a.usageMod == nil {
		return
	}
	today := a.usageToday
	if !a.usageNewLoaded {
		if v, ok := a.usageMod.TodayCached(); ok {
			today = v
		}
	}
	label := "今日 " + shortTokenCount(today.InputTokens+today.OutputTokens) + " tokens"
	t := theme.T(c)
	btn := ui.ButtonBase(c).Height(t.Size.HitTarget).Padding(0, t.Space.Px6).
		Radius(t.Radius.Control).Label(label)
	btn.Children(func() {
		ui.Text(c, label).FontSize(t.Text.Caption.Size).TextColor(t.Color.Fg.Muted)
	})
	if btn.Hovered() {
		btn.Background(t.Color.State.Hover)
	}
	if btn.Clicked() {
		a.router.Push("/usage")
	}
}

func shortTokenCount(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
