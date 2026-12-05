package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"poietica/internal/plugins"
)

func (a *App) pluginPanel(c *ui.Context, pluginID, panelID string) {
	p := a.style(c)
	var ref *plugins.PanelRef
	for _, panel := range a.plugins.Panels() {
		if panel.PluginID == pluginID && panel.ID == panelID {
			copied := panel
			ref = &copied
			break
		}
	}
	ui.Column(c).Fill().Background(p.Ground).Children(func() {
		ui.Row(c).Height(44).Padding(0, 20).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
			a.pIconButton(c, "arrow", "返回插件", 28, false, func() {
				a.router.Push("/plugins")
			})
			title := panelID
			sub := pluginID
			if ref != nil {
				title = ref.Title
				sub = ref.PluginName
			}
			ui.Column(c).Grow(1).Gap(1).Children(func() {
				ui.Text(c, title).FontSize(14).Bold().TextColor(p.Text)
				ui.Text(c, sub).FontSize(11).TextColor(p.TextMuted)
			})
			pButton(c, "重载", "refresh", buttonGhost, func() {
				if err := a.plugins.Reload(pluginID); err != nil {
					a.pluginError = err.Error()
				}
			})
		})
		if ref == nil {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Text(c, "这个面板已不可用。").FontSize(14).TextColor(p.TextMuted)
			})
			return
		}
		inputs := a.panelInputs(pluginID, panelID)
		node, err := a.plugins.RenderPanel(pluginID, panelID, inputs)
		if err != nil {
			ui.Column(c).Padding(24).Gap(8).Children(func() {
				ui.Text(c, "面板渲染失败").FontSize(14).Bold().TextColor(p.Danger)
				ui.Text(c, err.Error()).Font("Consolas").FontSize(11).TextColor(p.Danger).Selectable()
			})
			return
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(contentWidth).Margin(0, ui.Auto).
				Padding(16, 24, 24, 24).Children(func() {
				a.renderNode(c, pluginID, panelID, node)
			})
		})
	})
}

func (a *App) panelInputs(pluginID, panelID string) map[string]string {
	prefix := pluginID + "/" + panelID + "/"
	out := map[string]string{}
	for k, v := range a.pluginInputs {
		if strings.HasPrefix(k, prefix) {
			out[strings.TrimPrefix(k, prefix)] = v
		}
	}
	return out
}

func (a *App) runPanelAction(pluginID, panelID, action string) {
	if action == "" {
		return
	}
	if err := a.plugins.RunAction(pluginID, panelID, action, a.panelInputs(pluginID, panelID)); err != nil {
		a.pluginError = err.Error()
	}
}

func (a *App) renderNode(c *ui.Context, pluginID, panelID string, n plugins.Node) {
	p := a.style(c)
	switch n.Type {
	case "column":
		col := ui.Column(c).Gap(n.Gap).Padding(n.Padding)
		if n.Align != "" {
			col.AlignItems(alignOf(n.Align))
		}
		col.Children(func() {
			for _, ch := range n.Children {
				a.renderNode(c, pluginID, panelID, ch)
			}
		})
	case "row":
		row := ui.Row(c).Gap(n.Gap).Padding(n.Padding).AlignItems(ui.Center)
		if n.Align != "" {
			row.Justify(alignOf(n.Align))
		}
		row.Children(func() {
			for _, ch := range n.Children {
				a.renderNode(c, pluginID, panelID, ch)
			}
		})
	case "text":
		el := ui.Text(c, n.Text).FontSize(14).TextColor(p.Text)
		if n.Bold {
			el.Bold()
		}
		if n.Muted {
			el.TextColor(p.TextMuted)
		}
	case "heading":
		ui.Text(c, n.Text).FontSize(20).Bold().TextColor(p.Text)
	case "muted":
		ui.Text(c, n.Text).FontSize(12).TextColor(p.TextMuted)
	case "divider":
		a.pDivider(c)
	case "spacer":
		ui.Spacer(c)
	case "badge":
		pBadge(c, n.Text, p.TextMuted)
	case "code":
		ui.Text(c, n.Text).Font("Consolas").FontSize(12).Selectable().
			Padding(10).Radius(8).Background(p.Drawer).MaxLines(30)
	case "progress":
		v := float64(n.Level)
		if v > 1 {
			v /= 100
		}
		ui.Progress(c, v).Width(220)
	case "button", "primary_button":
		label := n.Text
		if label == "" {
			label = "Run"
		}
		variant := buttonSecondary
		if n.Type == "primary_button" {
			variant = buttonPrimary
		}
		action := n.Action
		pButton(c, label, "", variant, func() { a.runPanelAction(pluginID, panelID, action) })
	case "input":
		key := plugins.InputKey(pluginID, panelID, n.ID)
		val, ok := a.pluginInputs[key]
		if !ok {
			val = n.Value
		}
		in := a.pInput(c, &val, n.Placeholder, n.ID)
		if in.Changed() {
			a.pluginInputs[key] = val
		}
	}
}

func alignOf(s string) ui.Align {
	switch s {
	case "center":
		return ui.Center
	case "end":
		return ui.End
	default:
		return ui.Start
	}
}
