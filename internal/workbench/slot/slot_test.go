package slot_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/uitest"

	"veylo/internal/contract"
	"veylo/internal/workbench/slot"
)

func ctx(values map[string]string) slot.Context {
	return slot.Context{Values: values}
}

func TestWhenExpressions(t *testing.T) {
	cases := []struct {
		expr   string
		values map[string]string
		want   bool
	}{
		{"thread.active", map[string]string{"thread.active": "true"}, true},
		{"thread.active", nil, false},
		{"!thread.active", nil, true},
		{"thread.active && workspace.isGit", map[string]string{"thread.active": "true", "workspace.isGit": "true"}, true},
		{"thread.active && workspace.isGit", map[string]string{"thread.active": "true"}, false},
		{"thread.active || workspace.isGit", map[string]string{"workspace.isGit": "true"}, true},
		{"thread.active || workspace.isGit", map[string]string{"thread.active": "false", "workspace.isGit": "false"}, false},
		{"(thread.active || workspace.isGit) && composer.focused", map[string]string{"workspace.isGit": "true", "composer.focused": "yes"}, true},
		{"workspace.isGit == 'true'", map[string]string{"workspace.isGit": "true"}, true},
		{"workspace.isGit == \"false\"", map[string]string{"workspace.isGit": "true"}, false},
		{"workspace.isGit != 'true'", map[string]string{"workspace.isGit": "true"}, false},
		{"!thread.active && (workspace.isGit || composer.focused)", map[string]string{"composer.focused": "yes"}, true},
		// An unset value is "", not "false": the difference a renderer's
		// `tool.display_json != ''` depends on.
		{"tool.display_json != ''", map[string]string{"tool.display_json": ""}, false},
		{"tool.display_json != ''", map[string]string{"tool.display_json": "{}"}, true},
		{"tool.display_json == ''", map[string]string{"tool.display_json": ""}, true},
		{"tool.display_json", map[string]string{"tool.display_json": ""}, false},
	}
	for _, c := range cases {
		compiled := mustCompile(t, c.expr)
		if got := compiled(ctx(c.values)); got != c.want {
			t.Errorf("%q with %v = %v, want %v", c.expr, c.values, got, c.want)
		}
	}
}

func TestWhenRejectsBadSyntax(t *testing.T) {
	for _, expr := range []string{"", "thread.active &&", "(thread.active", "thread.active ==", "'unterminated", "thread.active &&& x"} {
		if _, err := slot.Compile(expr); err == nil {
			t.Errorf("compile(%q) succeeded", expr)
		}
	}
}

func TestOrderingIsDeterministic(t *testing.T) {
	r := slot.New()
	if err := r.Declare(contract.SlotComposerToolbar, slot.Spec{
		Groups:      []string{contract.GroupLeading, contract.GroupTrailing},
		Cardinality: slot.Cardinality{Kind: slot.Overflow, N: 3},
	}); err != nil {
		t.Fatal(err)
	}
	add := func(id, group string, rank int, source slot.Source) {
		t.Helper()
		if err := r.Add(slot.Contribution{ID: id, Slot: contract.SlotComposerToolbar, Group: group, Rank: rank, Source: source}); err != nil {
			t.Fatalf("Add %s: %v", id, err)
		}
	}
	add("z.trailing", contract.GroupTrailing, 1, slot.Builtin)
	add("a.leading", contract.GroupLeading, 5, slot.Plugin)
	add("b.leading", contract.GroupLeading, 5, slot.Builtin)
	add("c.leading", contract.GroupLeading, 1, slot.Builtin)

	got := r.Contributions(contract.SlotComposerToolbar, ctx(nil))
	want := []string{"c.leading", "b.leading", "a.leading", "z.trailing"}
	if len(got) != len(want) {
		t.Fatalf("got %v", ids(got))
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("order = %v, want %v", ids(got), want)
		}
	}
}

func TestConflictsAndFreeze(t *testing.T) {
	r := slot.New()
	if err := r.Declare(contract.SlotSidebarSection, slot.Spec{}); err != nil {
		t.Fatal(err)
	}
	c := slot.Contribution{ID: "a.one", Slot: contract.SlotSidebarSection, Source: slot.Builtin}
	if err := r.Add(c); err != nil {
		t.Fatal(err)
	}
	// The first registration wins; the second is rejected, not replaced.
	if err := r.Add(slot.Contribution{ID: "a.one", Slot: contract.SlotSidebarSection, Source: slot.Plugin}); err == nil {
		t.Fatal("duplicate ID accepted")
	}
	if len(r.Diagnostics()) == 0 {
		t.Fatal("no diagnostic for the conflict")
	}
	r.Freeze()
	if err := r.Add(slot.Contribution{ID: "b.two", Slot: contract.SlotSidebarSection, Source: slot.Builtin}); err == nil {
		t.Fatal("frozen registry accepted a builtin contribution")
	}
	if err := r.Add(slot.Contribution{ID: "c.plugin", Slot: contract.SlotSidebarSection, Source: slot.Plugin}); err != nil {
		t.Fatalf("plugin contribution after freeze: %v", err)
	}
}

func TestUnknownGroupAndSlotRejected(t *testing.T) {
	r := slot.New()
	if err := r.Declare(contract.SlotDockPanel, slot.Spec{Groups: []string{contract.GroupMain}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(slot.Contribution{ID: "a.x", Slot: "no.such.slot"}); err == nil {
		t.Fatal("undeclared slot accepted")
	}
	if err := r.Add(slot.Contribution{ID: "a.y", Slot: contract.SlotDockPanel, Group: "sideways"}); err == nil {
		t.Fatal("undeclared group accepted")
	}
}

func TestWhenFiltersContributions(t *testing.T) {
	r := slot.New()
	if err := r.Declare(contract.SlotMessageAction, slot.Spec{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(slot.Contribution{ID: "a.always", Slot: contract.SlotMessageAction, When: "thread.active"}); err != nil {
		t.Fatal(err)
	}
	if got := r.Contributions(contract.SlotMessageAction, ctx(nil)); len(got) != 0 {
		t.Fatalf("inactive thread showed %v", ids(got))
	}
	if got := r.Contributions(contract.SlotMessageAction, ctx(map[string]string{"thread.active": "true"})); len(got) != 1 {
		t.Fatalf("active thread showed %v", ids(got))
	}
}

func TestRemove(t *testing.T) {
	r := slot.New()
	_ = r.Declare(contract.SlotStatusbarItem, slot.Spec{})
	_ = r.Add(slot.Contribution{ID: "a.item", Slot: contract.SlotStatusbarItem, Source: slot.Plugin})
	r.Remove("a.item")
	if got := r.Contributions(contract.SlotStatusbarItem, ctx(nil)); len(got) != 0 {
		t.Fatalf("removed contribution still present: %v", ids(got))
	}
}

func TestTake(t *testing.T) {
	list := []slot.Contribution{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	shown, overflow := slot.Take(slot.Cardinality{Kind: slot.One}, list)
	if len(shown) != 1 || shown[0].ID != "a" || len(overflow) != 3 {
		t.Fatalf("One = %v / %v", ids(shown), ids(overflow))
	}
	shown, overflow = slot.Take(slot.Cardinality{Kind: slot.Overflow, N: 2}, list)
	if len(shown) != 2 || len(overflow) != 2 {
		t.Fatalf("Overflow = %v / %v", ids(shown), ids(overflow))
	}
	shown, overflow = slot.Take(slot.Cardinality{Kind: slot.Many}, list)
	if len(shown) != 4 || overflow != nil {
		t.Fatalf("Many = %v / %v", ids(shown), ids(overflow))
	}
}

func ids(list []slot.Contribution) []string {
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.ID
	}
	return out
}

func mustCompile(t *testing.T, src string) func(slot.Context) bool {
	t.Helper()
	fn, err := slot.Compile(src)
	if err != nil {
		t.Fatalf("compile(%q): %v", src, err)
	}
	return fn
}

// TestSlowRenderContributionIsReported checks plan 4.8 rule 5: a render
// contribution that spends over 2ms is reported through the dev reporter.
func TestSlowRenderContributionIsReported(t *testing.T) {
	reg := slot.New()
	reported := ""
	reg.ReportRender(func(id string, _ time.Duration) { reported = id })
	contrib := slot.Contribution{
		ID: "test.slow", Render: func(slot.Context) ui.Element {
			time.Sleep(3 * time.Millisecond)
			return ui.Element{}
		},
	}
	tt := uitest.New(t, func() {
		reg.RenderOne(contrib, slot.Context{})
	}, 100, 100)
	tt.Frame()
	if reported != "test.slow" {
		t.Fatalf("reported = %q", reported)
	}
}

// TestExclusiveSlotPreference checks plan 4.8 rule 3: the user's pick wins for
// a PerKey slot, and an unknown ID falls back to the deterministic order.
func TestExclusiveSlotPreference(t *testing.T) {
	reg := slot.New()
	list := []slot.Contribution{
		{ID: "builtin.read", Key: "read", Source: slot.Builtin},
		{ID: "plugin.x.read", Key: "read", Source: slot.Plugin},
	}
	if got := reg.PickKeyed(contract.SlotToolRenderer, list, "read"); len(got) != 1 || got[0].ID != "builtin.read" {
		t.Fatalf("default pick = %v", ids(got))
	}
	reg.SetPreferences(map[string]string{
		string(contract.SlotToolRenderer) + "/read": "plugin.x.read",
	})
	if got := reg.PickKeyed(contract.SlotToolRenderer, list, "read"); len(got) != 1 || got[0].ID != "plugin.x.read" {
		t.Fatalf("preferred pick = %v", ids(got))
	}
	reg.SetPreferences(map[string]string{
		string(contract.SlotToolRenderer) + "/read": "gone.renderer",
	})
	if got := reg.PickKeyed(contract.SlotToolRenderer, list, "read"); len(got) != 1 || got[0].ID != "builtin.read" {
		t.Fatalf("stale preference pick = %v", ids(got))
	}
	one := []slot.Contribution{{ID: "a.one"}, {ID: "b.two"}}
	reg.SetPreferences(map[string]string{string(contract.SlotSettingsPage): "b.two"})
	if got := reg.Pick(contract.SlotSettingsPage, one); len(got) != 1 || got[0].ID != "b.two" {
		t.Fatalf("One pick = %v", ids(got))
	}
}
