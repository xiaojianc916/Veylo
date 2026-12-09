package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/contract"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench/slot"
)

// auditCategory is one filter chip on the audit page.
type auditCategory struct {
	Key   string
	Label string
}

// auditCategories is the chip set; a function so no package-level mutable
// table exists.
func auditCategories() []auditCategory {
	return []auditCategory{
		{Key: "all", Label: locales.WbAuditAll()},
		{Key: "decisions", Label: locales.WbAuditDecisions()},
		{Key: "interactions", Label: locales.WbAuditInteractions()},
		{Key: "changes", Label: locales.WbAuditChanges()},
	}
}

// auditMatch reports whether an event belongs to a category. "all" keeps the
// decision, interaction and change facts the page is for.
func auditMatch(e core.SessionEvent, category string) bool {
	switch category {
	case "decisions":
		return e.Type == core.TypeToolDecided || e.Type == core.TypeToolFinished
	case "interactions":
		return e.Type == core.TypeInteractionRequested || e.Type == core.TypeInteractionResolved
	case "changes":
		return e.Type == core.TypeChangeRecorded || e.Type == core.TypeChangeRestored
	}
	switch e.Type {
	case core.TypeToolDecided, core.TypeInteractionRequested, core.TypeInteractionResolved,
		core.TypeToolFinished, core.TypeChangeRecorded, core.TypeChangeRestored:
		return true
	}
	return false
}

// auditPage lists the durable decisions of the open conversation: every
// tool.decided with its mode, source and reason, plus interactions and their
// resolutions. It reads the session's ring, so it shows recent history without
// a second query path, and the chips filter it by fact category.
func (a *App) auditPage() {
	events := a.recentEvents(500)
	filter := a.auditFilter
	root := ui.Column().Style(s.Width(s.Percent(100)), s.MaxWidth(820), s.Margin(0, s.AutoMargin), s.Padding(28, 32, 56, 32), s.Gap(16))
	scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill))
	scroll.Children(func() {
		root.Children(func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				comp.Text(comp.TextProps{Text: locales.WbNavAudit(), Style: theme.T().Text.PageTitle, Color: theme.T().Color.Fg.Default})
				comp.Text(comp.TextProps{Text: locales.WbAuditDesc(), Style: theme.T().Text.Caption, Color: theme.T().Color.Fg.Subtle})
			})
			ui.Dynamic(func() {
				selected := filter.Get()
				ui.Row().Style(s.Gap(theme.T().Space.Px6)).Children(func() {
					for _, category := range auditCategories() {
						category := category
						comp.Chip(comp.ChipProps{
							Label:    category.Label,
							Selected: selected == category.Key,
							OnClick:  func() { filter.Set(category.Key) },
						})
					}
				})
			})
			ui.Dynamic(func() {
				selected := filter.Get()
				var rows []core.SessionEvent
				for _, e := range events {
					if auditMatch(e, selected) {
						rows = append(rows, e)
					}
				}
				if len(rows) == 0 {
					pattern.EmptyState(pattern.EmptyStateProps{
						Icon: icon.Shield, Title: locales.WbAuditEmpty(), Description: locales.WbAuditEmptyHint(),
					})
					return
				}
				for _, e := range rows {
					auditRow(e)
				}
			})
		})
	})
}

func auditRow(e core.SessionEvent) {
	t := theme.T()
	row := ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space.Px8, t.Space.Px12), s.Gap(t.Space.Px2), s.Radius(t.Radius.Control), s.Background(t.Color.Bg.Surface))
	row.Children(func() {
		ui.Row().Style(s.Gap(t.Space.Px8), s.Align(s.Center)).Children(func() {
			comp.Badge(comp.BadgeProps{Label: string(e.Type), Tone: comp.RoleNeutral})
			comp.Text(comp.TextProps{Text: e.At.Local().Format(time.RFC3339), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			if e.Turn != "" {
				comp.Text(comp.TextProps{Text: string(e.Turn), Style: t.Text.Caption, Color: t.Color.Fg.Disabled})
			}
		})
		comp.Text(comp.TextProps{
			Text: truncateJSON(e.Payload, 400), Style: t.Text.Code, Color: t.Color.Fg.Muted, Selectable: true,
		})
	})
}

// eventInspector is the dev-only dock panel. It shows each provider call of
// the session plus the raw event stream of the open conversation.
func (a *App) eventInspector() {
	t := theme.T()
	requests := a.modelTrace.snapshot()
	if len(requests) > 10 {
		requests = requests[len(requests)-10:]
	}
	events := a.recentEvents(200)
	col := ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space.Px4))
	col.Children(func() {
		comp.Text(comp.TextProps{Text: locales.WbModelRequests(), Style: t.Text.Title, Color: t.Color.Fg.Default})
		if len(requests) == 0 {
			comp.Text(comp.TextProps{Text: locales.WbModelRequestsEmpty(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
		}
		for _, r := range requests {
			ui.Row().Style(s.Gap(t.Space.Px6), s.Align(s.Center)).Children(func() {
				comp.Text(comp.TextProps{Text: r.At.Local().Format("15:04:05"), Style: t.Text.Code, Color: t.Color.Fg.Disabled})
				comp.Badge(comp.BadgeProps{Label: r.Model, Tone: comp.RoleNeutral})
				comp.Text(comp.TextProps{Text: requestMeta(r), Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			})
		}
		comp.Text(comp.TextProps{Text: locales.WbEventsTitle(), Style: t.Text.Title, Color: t.Color.Fg.Default})
		if len(events) == 0 {
			comp.Text(comp.TextProps{Text: locales.WbAuditEmptyHint(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
			return
		}
		scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill))
		scroll.Children(func() {
			for _, e := range events {
				ui.Row().Style(s.Gap(t.Space.Px6)).Children(func() {
					comp.Text(comp.TextProps{Text: itoaSeq(e.Seq), Style: t.Text.Code, Color: t.Color.Fg.Disabled})
					comp.Text(comp.TextProps{Text: string(e.Type), Style: t.Text.Code, Color: t.Color.Fg.Muted})
				})
				comp.Text(comp.TextProps{
					Text: truncateJSON(e.Payload, 200), Style: t.Text.Code, Color: t.Color.Fg.Subtle, Selectable: true,
				})
			}
		})
	})
}

// requestMeta is one line of counts, timing and outcome for the inspector.
func requestMeta(r modelRequest) string {
	parts := []string{fmt.Sprintf("%d msgs", r.Messages)}
	if r.Tools > 0 {
		parts = append(parts, fmt.Sprintf("%d tools", r.Tools))
	}
	parts = append(parts, r.Elapsed.Round(time.Millisecond).String())
	if r.UsageIn > 0 || r.UsageOut > 0 {
		parts = append(parts, fmt.Sprintf("%d→%d tok", r.UsageIn, r.UsageOut))
	}
	if !r.Done && r.Err == "" {
		parts = append(parts, "running")
	}
	if r.Err != "" {
		parts = append(parts, r.Err)
	}
	return strings.Join(parts, " · ")
}

func itoaSeq(seq uint64) string {
	if seq == 0 {
		return "0"
	}
	var out []byte
	for seq > 0 {
		out = append([]byte{byte('0' + seq%10)}, out...)
		seq /= 10
	}
	return string(out)
}

// recentEvents reads the open thread's newest events without blocking the UI
// for long: it is a ring copy, guarded by the actor's lock.
func (a *App) recentEvents(limit int) []core.SessionEvent {
	if a.chatSession == nil || a.chat.Thread == "" || a.conv == nil {
		return nil
	}
	events, err := a.conv.Recent(context.Background(), contract.ThreadID(a.chat.Thread), limit)
	if err != nil {
		return nil
	}
	return events
}

func truncateJSON(raw json.RawMessage, n int) string {
	text := strings.TrimSpace(string(raw))
	if len(text) <= n {
		return text
	}
	return text[:n] + "…"
}

// ExportDiagnostics writes a redacted snapshot of the build, settings and the
// open conversation's recent events next to the database, and reveals it. It is
// the "export diagnostics package" of plan 7.3 without a zip dependency.
func (a *App) ExportDiagnostics() {
	payload := map[string]any{
		"version":   a.opts.Version,
		"generated": time.Now().Format(time.RFC3339),
		"platform":  runtime.GOOS,
	}
	if a.settingsStore != nil {
		if values, _, err := a.settingsStore.Resolve(context.Background(), a.scopeForRoot(a.defaultWorkspace())); err == nil {
			payload["settings"] = values
		}
	}
	if events := a.recentEvents(500); len(events) > 0 {
		payload["events"] = events
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		a.chat.Err = err.Error()
		a.invalidate()
		return
	}
	path := filepath.Join(a.paths.Dir, "diagnostics-"+time.Now().Format("20060102-150405")+".json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		a.chat.Err = err.Error()
		a.invalidate()
		return
	}
	a.chat.Err = locales.WbDiagExported(path)
	a.invalidate()
}

// registerDebugPanels adds the audit page and the dev-only event inspector.
func (a *App) registerDebugPanels() {
	if a.slots == nil {
		return
	}
	_ = a.slots.Add(slot.Contribution{
		ID: "app.settings.audit", Slot: contract.SlotSettingsPage, Key: "audit",
		Title: locales.WbNavAudit(), Icon: "shield-check",
		Group: contract.GroupSettingsSystem, Rank: 25, Source: slot.Builtin,
		Render: func(_ slot.Context) ui.Element {
			a.auditPage()
			return ui.Element{}
		},
	})
	_ = a.slots.Add(slot.Contribution{
		ID: "app.dock.events", Slot: contract.SlotDockPanel,
		Title: locales.WbEventsTitle(), Icon: "terminal",
		Rank: 90, When: "app.dev", Source: slot.Builtin,
		Render: func(_ slot.Context) ui.Element {
			a.eventInspector()
			return ui.Element{}
		},
	})
}
