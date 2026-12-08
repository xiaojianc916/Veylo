package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/workbench/slot"
	sdk "veylo/sdk/api"
	"veylo/sdk/uischema"

	"veylo/internal/plugin/host"
)

// Contribute registers every plugin panel in the dock slot. It reconciles the
// plugin-source contributions only, so built-in panels keep their IDs and
// order. The host supplies data; this package is the one place that turns it
// into interface contributions (plan §6.2).
func Contribute(r *slot.Registry, panels []host.Panel, model *Model) {
	ctx := slot.Context{}
	for _, existing := range r.Contributions(contract.SlotDockPanel, ctx) {
		if existing.Source == slot.Plugin {
			r.Remove(existing.ID)
		}
	}
	for _, panel := range panels {
		if panel.Slot != sdk.SlotDockPanel {
			continue
		}
		ref := panel
		_ = r.Add(slot.Contribution{
			ID: "plugin." + ref.ID, Slot: contract.SlotDockPanel,
			Title: ref.Title, Group: contract.GroupMain, Rank: ref.Rank,
			When: ref.When, Source: slot.Plugin,
			Render: func(_ slot.Context) ui.Element {
				return model.PanelPane(ref.PluginID, ref.ID)
			},
		})
	}
}

// PanelPane draws one panel from its snapshot. A render in flight shows a
// progress bar over the previous tree, and a paused panel gets a retry.
//
// The pane mounts once: its body follows the model's revision, so a snapshot
// that arrives asynchronously redraws it without rebuilding the window's view.
func (m *Model) PanelPane(pluginID, panel string) ui.Element {
	key := Key(pluginID, panel)
	m.Open(pluginID, panel)
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(6))
	root.Children(func() {
		ui.Dynamic(func() {
			m.revision.Get()
			snap := m.Snapshot(key)
			if snap.Title != "" {
				ui.Text(snap.Title)
			}
			// The old tree stays readable while a slow render runs; the bar only
			// appears after the 300ms threshold, not on every keystroke.
			if snap.Loading && snap.Slow {
				ui.ProgressBar(0.5)
			}
			if snap.Err != "" {
				ui.Text(snap.Err)
			}
			if snap.Notice != "" {
				ui.Text(snap.Notice)
			}
			if snap.Err != "" || snap.Paused {
				retry := comp.Button(comp.ButtonProps{
					Label: locales.PlugRetry(), Icon: icon.Refresh, Size: comp.SizeSM, Variant: comp.Secondary,
				})
				retry.OnClick(func() {
					m.Retry(key)
					m.changed()
				})
			}
			Render(snap.Root, m.formOf(key), panelActions{m: m, key: key})
		})
	})
	return root
}

func (m *Model) formOf(key string) *Form {
	if panel, ok := m.Panel(key); ok {
		return panel.Form
	}
	return NewForm()
}

type panelActions struct {
	m   *Model
	key string
}

func (a panelActions) Change(node uischema.Node) {
	a.m.Change(a.key, node)
}

func (a panelActions) Click(node uischema.Node) {
	a.m.Action(a.key, node.ID, node)
	a.m.changed()
}
