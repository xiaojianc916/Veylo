package app

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/contract"
	"veylo/internal/locales"
	pluginview "veylo/internal/plugin/view"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/icon"
	"veylo/internal/ui/theme"
	"veylo/internal/workbench"
	"veylo/sdk/uischema"
)

// registerSurfaceContributions fills the conversation's extension points: the
// thread header, per-message actions and per-tool renderers. The conversation
// view owns the regions and draws whatever the registry returns; the app is
// just one contributor.
func (a *App) registerSurfaceContributions() {
	if a.slots == nil {
		return
	}
	_ = a.slots.Add(workbench.Contribution{
		ID: "app.thread.fork", Slot: contract.SlotThreadHeaderAction,
		Group: contract.GroupTrailing, Rank: 10, When: "thread.active",
		Source: workbench.Builtin,
		Render: func(c *ui.Context, sc workbench.SlotContext) ui.Element {
			t := theme.T(c)
			btn := comp.IconButton(c, comp.IconButtonProps{
				Icon: icon.Fork, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.WbForkThread(),
			})
			if btn.Clicked() {
				id := string(sc.Thread)
				if id != "" {
					a.ForkThread(id, 0)
				}
			}
			_ = t
			return btn
		},
	})
	_ = a.slots.Add(workbench.Contribution{
		ID: "app.message.copy", Slot: contract.SlotMessageAction,
		Group: contract.GroupTrailing, Rank: 10, When: "message.id != ''",
		Source: workbench.Builtin,
		Render: func(c *ui.Context, sc workbench.SlotContext) ui.Element {
			btn := comp.IconButton(c, comp.IconButtonProps{
				Icon: icon.Copy, Size: comp.SizeSM, Variant: comp.Ghost, A11yName: locales.WbCopyMessage(),
			})
			if btn.Clicked() {
				if text := a.messageText(sc.Get("message.id")); text != "" {
					mygo.Clipboard.WriteText(text)
				}
			}
			return btn
		},
	})
	_ = a.slots.Add(workbench.Contribution{
		ID: "app.tool.uischema", Slot: contract.SlotToolRenderer,
		Key: "*", When: "tool.display_json != ''",
		Source: workbench.Builtin,
		Render: func(c *ui.Context, sc workbench.SlotContext) ui.Element {
			raw := sc.Get("tool.display_json")
			if strings.TrimSpace(raw) == "" {
				return ui.Column(c)
			}
			var root uischema.Node
			if err := json.Unmarshal([]byte(raw), &root); err != nil {
				return ui.Column(c)
			}
			return pluginview.Render(c, root, pluginview.NewForm(), pluginview.ReadOnly())
		},
	})
}

// messageText returns the assistant or user text of a message in the open
// thread, for the copy action.
func (a *App) messageText(id string) string {
	if id == "" {
		return ""
	}
	for _, msg := range a.chat.View.Projection.Messages {
		if msg.ID != id {
			continue
		}
		var parts []string
		for _, p := range msg.Parts {
			if p.Kind == core.PartText && p.Text != "" {
				parts = append(parts, p.Text)
			}
		}
		return strings.Join(parts, "\n\n")
	}
	return ""
}
