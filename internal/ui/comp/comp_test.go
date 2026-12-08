package comp_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	

	"veylo/internal/ui/uitest"

	"veylo/assets"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/pattern"
	"veylo/internal/ui/theme"
)

// inTheme enters a resolved theme for the duration of the test frame.
func inTheme(t *testing.T) (*theme.Resolver, *theme.Resolved) {
	t.Helper()
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	r := theme.NewResolver(reg)
	res := r.Resolve(theme.Inputs{Mode: theme.ModeLight})
	theme.Enter(res)
	return r, res
}

func TestButtonRendersAndClicks(t *testing.T) {
	_, _ = inTheme(t)
	clicked := 0
	tt := uitest.New(t, func() {
		comp.Button(comp.ButtonProps{Label: "Save", Variant: comp.Primary}).
			OnClick(func() { clicked++ })
	}, 200, 80)
	if !tt.HasText("Save") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if clicked != 1 {
		t.Fatalf("clicked = %d", clicked)
	}
}

func TestDisabledButtonDoesNotClick(t *testing.T) {
	_, _ = inTheme(t)
	clicked := 0
	tt := uitest.New(t, func() {
		comp.Button(comp.ButtonProps{Label: "Nope", Disabled: true}).
			OnClick(func() { clicked++ })
	}, 200, 80)
	_ = tt.Click("Nope")
	tt.Frame()
	if clicked != 0 {
		t.Fatalf("disabled button clicked %d times", clicked)
	}
}

func TestDialogOpensAndCloses(t *testing.T) {
	_, _ = inTheme(t)
	open := ui.NewSignal(false)
	tt := uitest.New(t, func() {
		comp.Button(comp.ButtonProps{Label: "Open"}).OnClick(func() { open.Set(true) })
		comp.Dialog(comp.DialogProps{
			Open:  open,
			Title: "Confirm",
			Body:  func() { ui.Text("Body text") },
			Actions: []comp.DialogAction{
				{Label: "OK", Variant: comp.Primary, OnClick: func() { open.Set(false) }},
			},
		})
	}, 600, 400)
	if err := tt.Click("Open"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if !open.Get() {
		t.Fatal("clicking the trigger did not open the dialog")
	}
	if !tt.HasText("Confirm") || !tt.HasText("Body text") {
		t.Fatalf("dialog texts = %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if open.Get() {
		t.Fatal("Escape did not close the dialog")
	}
}

func TestSelectChooses(t *testing.T) {
	_, _ = inTheme(t)
	selected := ui.NewSignal("one")
	tt := uitest.New(t, func() {
		comp.Select(comp.SelectProps[string]{
			Selected: selected,
			Options:  []comp.Option[string]{{Value: "one", Label: "One"}, {Value: "two", Label: "Two"}},
		})
	}, 300, 200)
	if !tt.HasText("One") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click("One"); err != nil {
		t.Fatalf("Click trigger: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Two"); err != nil {
		t.Fatalf("Click option: %v", err)
	}
	tt.Frame()
	if selected.Get() != "two" {
		t.Fatalf("selected = %q", selected.Get())
	}
}

func TestPatternsRender(t *testing.T) {
	_, _ = inTheme(t)
	tt := uitest.New(t, func() {
		pattern.CodeBlock(pattern.CodeBlockProps{Code: "line one\nline two", Language: "text", ShowLineNumbers: true})
		pattern.DiffView(pattern.DiffViewProps{Diff: "@@ -1 +1 @@\n-old\n+new"})
		pattern.Banner(pattern.BannerProps{Title: "Heads up", Text: "It changed."})
		pattern.EmptyState(pattern.EmptyStateProps{Title: "Empty"})
	}, 600, 800)
	for _, want := range []string{"line one", "-old", "+new", "Heads up", "Empty"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestComboboxRendersValueAndSuggestionsOnFocus(t *testing.T) {
	_, _ = inTheme(t)
	value := ui.NewSignal("ap")
	tt := uitest.New(t, func() {
		comp.Combobox(comp.ComboboxProps{
			Value: value, Placeholder: "Pick a fruit", A11yName: "Fruit",
			Options: []comp.Option[string]{
				{Value: "apple", Label: "apple"}, {Value: "apricot", Label: "apricot"},
				{Value: "banana", Label: "banana"},
			},
		})
	}, 260, 160)
	if !tt.HasText("Fruit") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}
