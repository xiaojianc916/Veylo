package app

import (
	"context"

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
			data := usageview.PageData{
				Input: sum.Input, Output: sum.Output, CacheRead: sum.CacheRead,
				CacheWrite: sum.CacheWrite, Calls: sum.Calls, Days: 30, Cost: sum.Cost,
			}
			for _, d := range sum.ByDay {
				data.Daily = append(data.Daily, usageview.Day{
					Label: d.Day, Input: d.Input, Output: d.Output,
					CacheRead: d.CacheRead, CacheWrite: d.CacheWrite, Calls: d.Calls, Cost: d.Cost,
				})
			}
			for _, m := range sum.ByModel {
				data.Models = append(data.Models, usageview.Model{
					Name: m.Model, Input: m.Input, Output: m.Output, Calls: m.Calls, Cost: m.Cost,
				})
			}
			a.usage.View.Data.Set(data)
			a.usage.Loaded = true
			a.invalidate()
		})
	}()
}

// prepareUsagePage loads the summary the first time the page opens. It writes,
// so tick calls it through prepareRoute, never a view body; the page only
// draws.
func (a *App) prepareUsagePage() {
	if a.usageMod == nil || a.usage.Loading || a.usage.Loaded {
		return
	}
	a.refreshUsageNew()
}

// usageSettingsPage renders usage inside the settings frame.
func (a *App) usageSettingsPage() {
	if a.usageMod == nil {
		return
	}
	data := a.usage.View.Data.Peek()
	pattern.SettingsPage(pattern.SettingsPageProps{
		Title:       locales.UsageTitle(),
		Description: locales.UsageSubtitle(data.Days),
		Body:        func() { a.usage.View.Body() },
	})
}
