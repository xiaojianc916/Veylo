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

// usageDays is the ledger the usage page reads: the heatmap's 26 whole weeks.
const usageDays = 182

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

// refreshUsageNew reloads the usage ledger without blocking the UI.
func (a *App) refreshUsageNew() {
	if a.usageMod == nil || a.usage.Loading {
		return
	}
	a.usage.Loading = true
	go func() {
		ledger, err := a.usageMod.Ledger(context.Background(), usageDays)
		a.uiPost(func() {
			a.usage.Loading = false
			if err != nil {
				a.logger.Warn("usage ledger", "err", err)
				return
			}
			data := usageview.PageData{Ready: true}
			for _, d := range ledger.Daily {
				data.Daily = append(data.Daily, usageview.Day{
					Day: d.Day, Input: d.Input, Output: d.Output,
					CacheRead: d.CacheRead, CacheWrite: d.CacheWrite, Calls: d.Calls,
				})
			}
			for _, m := range ledger.ModelDays {
				data.ModelDays = append(data.ModelDays, usageview.ModelDay{
					Day: m.Day, Model: m.Model, Input: m.Input, Output: m.Output,
				})
			}
			for _, td := range ledger.ThreadDays {
				data.ThreadDays = append(data.ThreadDays, usageview.ThreadDay{
					Thread: td.Thread, Day: td.Day,
				})
			}
			a.usage.View.Data.Set(data)
			a.usage.Loaded = true
			a.invalidate()
		})
	}()
}

// prepareUsagePage loads the ledger the first time the page opens. It writes,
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
	pattern.SettingsPage(pattern.SettingsPageProps{
		Title: locales.UsageTitle(),
		Body:  func() { a.usage.View.Body() },
	})
}
