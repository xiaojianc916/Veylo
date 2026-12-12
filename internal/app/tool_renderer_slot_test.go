package app

import (
	"testing"

	"veylo/internal/contract"
)

func TestToolRendererSlotSkipsRowsWithoutDisplay(t *testing.T) {
	a := newTestApp(t)
	ctx := a.slotContext()
	ctx.Values["tool.name"] = "shell"
	ctx.Values["tool.call"] = "c1"
	ctx.Values["tool.display"] = ""
	ctx.Values["tool.display_json"] = ""
	if list := a.slots.Contributions(contract.SlotToolRenderer, ctx); len(list) != 0 {
		for _, c := range list {
			t.Logf("matched %s", c.ID)
		}
		t.Fatalf("a shell row with no display matched %d renderers", len(list))
	}
	ctx.Values["tool.display_json"] = `{"type":"text","text":"hi"}`
	if list := a.slots.Contributions(contract.SlotToolRenderer, ctx); len(list) != 1 {
		t.Fatalf("a row with a display matched %d renderers, want 1", len(list))
	}
}
