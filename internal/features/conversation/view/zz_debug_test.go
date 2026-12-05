package view_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"poietica/assets"
	"poietica/internal/agent/core"
	"poietica/internal/features/conversation/view"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/theme"
)

func TestDebugWithTheme(t *testing.T) {
	reg, _ := theme.NewRegistry(assets.Themes())
	r := theme.NewResolver(reg)
	theme.Enter(r.Resolve(theme.Inputs{Mode: theme.ModeLight}))
	got := false
	tt := ui.NewTester(func(c *ui.Context) {
		b := comp.Button(c, comp.ButtonProps{Label: "Allow"})
		if b.Clicked() {
			got = true
		}
	}, 900, 400)
	if err := tt.Click("Allow"); err != nil {
		t.Log("err", err)
	}
	tt.Frame()
	t.Log("plain themed got", got)
	theme.Exit()

	in := approvalInteraction(t)
	got2 := false
	tt2 := ui.NewTester(func(c *ui.Context) {
		view.InteractionCard(c, in, func(core.InteractionID, core.Response) { got2 = true })
	}, 900, 400)
	if err := tt2.Click("全部允许"); err != nil {
		t.Log("card err", err)
	}
	tt2.Frame()
	t.Log("card got", got2)
}
