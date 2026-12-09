package view_test

import (
	"testing"

	"veylo/assets"
	"veylo/internal/contract"
	"veylo/internal/features/conversation/view"
	"veylo/internal/ui/theme"
	"veylo/internal/ui/uitest"
)

// TestThreadRowSelectionIsQuiet guards the shell's selected fill: the list
// must not paint the engine's accent (a saturated teal) over a chosen row
// while it has the focus. It uses the same gray as the navigation rows.
func TestThreadRowSelectionIsQuiet(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("theme registry: %v", err)
	}
	res := theme.NewResolver(reg).Resolve(theme.Inputs{Mode: theme.ModeDark})
	theme.Enter(res)

	side := view.NewSidebar()
	side.Entries = []view.SidebarEntry{{
		ID: contract.ThreadID("t1"), Kind: "chat", Title: "Thread",
	}}
	side.Selected.Set("t1")
	tt := uitest.New(t, func() { _ = side.View() }, 280, 320)
	r, ok := tt.Find("Thread")
	if !ok {
		t.Fatalf("row missing in %q", tt.Texts())
	}
	// Well inside the row and clear of its label and time.
	got := tt.Image().RGBAAt(int(r.X+r.W*3/4), int(r.Y+r.H/2))
	if d := int(got.B) - int(got.R); d > 12 || d < -12 {
		t.Fatalf("selected row fill = %v, want the quiet gray, not the accent", got)
	}
}
