package view_test

import (
	"testing"


	

	"veylo/internal/ui/uitest"

	"veylo/assets"
	"veylo/internal/plugin/view"
	"veylo/internal/ui/theme"
	"veylo/sdk/uischema"
)

func inTheme(t *testing.T) {
	t.Helper()
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatal(err)
	}
	theme.Enter(theme.NewResolver(reg).Resolve(theme.Inputs{Mode: theme.ModeLight}))
}

type recorder struct{ clicked []string }

func (r *recorder) Click(n uischema.Node) { r.clicked = append(r.clicked, n.ID) }

func tree() uischema.Node {
	return uischema.Node{Type: uischema.Stack, Children: []uischema.Node{
		{Type: uischema.Text, Text: "Panel heading"},
		{Type: uischema.Markdown, Text: "**bold** text"},
		{Type: uischema.Card, Children: []uischema.Node{
			{Type: uischema.Input, ID: "name", Label: "Name", Value: "web"},
			{Type: uischema.Checkbox, ID: "on", Label: "Enabled", Checked: true},
			{Type: uischema.Select, ID: "mode", Label: "Mode", Options: []uischema.Option{
				{Value: "a", Label: "Alpha"}, {Value: "b", Label: "Beta"},
			}, Value: "a"},
		}},
		{Type: uischema.Badge, Text: "ok", Level: "success"},
		{Type: uischema.Progress, Fraction: 0.5},
		{Type: uischema.Button, ID: "go", Text: "Go", Action: &uischema.Action{Kind: "click"}},
		{Type: uischema.Divider},
	}}
}

func TestRenderDrawsTheTree(t *testing.T) {
	inTheme(t)
	act := &recorder{}
	tt := uitest.New(t, func() {
		view.Render(tree(), nil, act)
	}, 600, 600)
	for _, want := range []string{"Panel heading", "bold", "Name", "Enabled", "ok", "Go"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(act.clicked) != 1 || act.clicked[0] != "go" {
		t.Fatalf("clicked = %v", act.clicked)
	}
}

func TestRenderDisablesButtonsWithoutAction(t *testing.T) {
	inTheme(t)
	act := &recorder{}
	root := uischema.Node{Type: uischema.Button, ID: "quiet", Text: "Quiet"}
	tt := uitest.New(t, func() { view.Render(root, nil, act) }, 300, 100)
	_ = tt.Click("Quiet")
	tt.Frame()
	if len(act.clicked) != 0 {
		t.Fatalf("clicked = %v", act.clicked)
	}
}

func TestFormKeepsTypedValues(t *testing.T) {
	form := view.NewForm()
	root := uischema.Node{Type: uischema.Input, ID: "name", Value: "web"}
	sig := form.Text(root)
	if got := sig.Peek(); got != "web" {
		t.Fatalf("initial = %q", got)
	}
	sig.Set("typed")
	again := form.Text(uischema.Node{Type: uischema.Input, ID: "name", Value: "other"})
	if got := again.Peek(); got != "typed" {
		t.Fatalf("form lost the typed value: %q", got)
	}
}

func TestRenderUnknownNodeIsSafe(t *testing.T) {
	inTheme(t)
	root := uischema.Node{Type: "widget", Text: "x"}
	tt := uitest.New(t, func() { view.Render(root, nil, nil) }, 200, 60)
	if !tt.HasText("[widget]") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}
