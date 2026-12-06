package app

import (
	"context"

	"github.com/egoist/mygo/ui"

	"poietica/internal/contract"
	usageview "poietica/internal/features/usage/view"
	"poietica/internal/locales"
	"poietica/internal/ui/comp"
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
			a.usageNewLoaded = true
			a.invalidate()
		})
	}()
}

// usageSettingsPage renders usage inside the settings frame, where the
// settings navigation's 用量 section lives.
func (a *App) usageSettingsPage(c *ui.Context) {
	if a.usageMod == nil {
		return
	}
	if !a.usageNewLoaded && !a.usageNewLoading {
		a.refreshUsageNew()
	}
	t := theme.T(c)
	p := &usageview.Page{Data: a.usageData, OnRefresh: a.refreshUsageNew}
	a.settingsPage(c, locales.UsageTitle(), func() {
		comp.Text(c, comp.TextProps{
			Text: locales.UsageSubtitle(p.Data.Days), Style: t.Text.Caption, Color: t.Color.Fg.Subtle,
		})
		p.Body(c)
	})
}
