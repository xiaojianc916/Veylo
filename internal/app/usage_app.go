package app

import (
	"context"

	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	usageview "veylo/internal/features/usage/view"
	"veylo/internal/locales"
	"veylo/internal/ui/pattern"
)

// modelPrices implements usage.PriceSource over the model profiles.
type modelPrices struct{ a *App }

func (p modelPrices) Price(model string) (contract.Pricing, bool) {
	for _, profile := range p.a.modelState.Profiles {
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
	if a.usageMod == nil || a.usage.Loading {
		return
	}
	a.usage.Loading = true
	go func() {
		sum, err := a.usageMod.Summary(context.Background(), 30)
		a.uiPost(func() {
			a.usage.Loading = false
			if err != nil {
				a.logger.Warn("usage summary", "err", err)
				return
			}
			a.usage.Data = usageview.PageData{
				Input: sum.Input, Output: sum.Output, CacheRead: sum.CacheRead,
				CacheWrite: sum.CacheWrite, Calls: sum.Calls, Days: 30, Cost: sum.Cost,
			}
			for _, d := range sum.ByDay {
				a.usage.Data.Daily = append(a.usage.Data.Daily, usageview.Day{
					Label: d.Day, Input: d.Input, Output: d.Output,
					CacheRead: d.CacheRead, CacheWrite: d.CacheWrite, Calls: d.Calls, Cost: d.Cost,
				})
			}
			for _, m := range sum.ByModel {
				a.usage.Data.Models = append(a.usage.Data.Models, usageview.Model{
					Name: m.Model, Input: m.Input, Output: m.Output, Calls: m.Calls, Cost: m.Cost,
				})
			}
			a.usage.Loaded = true
			a.invalidate()
		})
	}()
}

// usageSettingsPage renders usage inside the settings frame.
func (a *App) usageSettingsPage(c *ui.Context) {
	if a.usageMod == nil {
		return
	}
	if !a.usage.Loaded && !a.usage.Loading {
		a.refreshUsageNew()
	}
	p := &usageview.Page{Data: a.usage.Data, OnRefresh: a.refreshUsageNew}
	pattern.SettingsPage(c, pattern.SettingsPageProps{
		Title:       locales.UsageTitle(),
		Description: locales.UsageSubtitle(p.Data.Days),
		Body:        func() { p.Body(c) },
	})
}
