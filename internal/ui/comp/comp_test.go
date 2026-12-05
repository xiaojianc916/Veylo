package comp_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/assets"
	"poietica/internal/ui/comp"
	"poietica/internal/ui/gallery"
	"poietica/internal/ui/pattern"
	"poietica/internal/ui/theme"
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
	tt := ui.NewTester(func(c *ui.Context) {
		btn := comp.Button(c, comp.ButtonProps{Label: "Save", Variant: comp.Primary})
		if btn.Clicked() {
			clicked++
		}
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
	tt := ui.NewTester(func(c *ui.Context) {
		btn := comp.Button(c, comp.ButtonProps{Label: "Nope", Disabled: true})
		if btn.Clicked() {
			clicked++
		}
	}, 200, 80)
	_ = tt.Click("Nope")
	tt.Frame()
	if clicked != 0 {
		t.Fatalf("disabled button clicked %d times", clicked)
	}
}

func TestDialogOpensAndCloses(t *testing.T) {
	_, _ = inTheme(t)
	open := false
	tt := ui.NewTester(func(c *ui.Context) {
		btn := comp.Button(c, comp.ButtonProps{Label: "Open"})
		if btn.Clicked() {
			open = true
		}
		comp.Dialog(c, comp.DialogProps{
			Open:  &open,
			Title: "Confirm",
			Body:  func() { ui.Text(c, "Body text") },
			Actions: []comp.DialogAction{
				{Label: "OK", Variant: comp.Primary, OnClick: func() { open = false }},
			},
		})
	}, 600, 400)
	if err := tt.Click("Open"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	tt.Frame()
	if !open {
		t.Fatal("clicking the trigger did not open the dialog")
	}
	if !tt.HasText("Confirm") || !tt.HasText("Body text") {
		t.Fatalf("dialog texts = %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if open {
		t.Fatal("Escape did not close the dialog")
	}
}

func TestSelectChooses(t *testing.T) {
	_, _ = inTheme(t)
	selected := "one"
	tt := ui.NewTester(func(c *ui.Context) {
		comp.Select(c, comp.SelectProps[string]{
			Selected: &selected,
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
	if selected != "two" {
		t.Fatalf("selected = %q", selected)
	}
}

func TestPatternsRender(t *testing.T) {
	_, _ = inTheme(t)
	tt := ui.NewTester(func(c *ui.Context) {
		pattern.CodeBlock(c, pattern.CodeBlockProps{Code: "line one\nline two", Language: "text", ShowLineNumbers: true})
		pattern.DiffView(c, pattern.DiffViewProps{Diff: "@@ -1 +1 @@\n-old\n+new"})
		pattern.Banner(c, pattern.BannerProps{Title: "Heads up", Text: "It changed."})
		pattern.EmptyState(c, pattern.EmptyStateProps{Title: "Empty"})
	}, 600, 800)
	for _, want := range []string{"line one", "-old", "+new", "Heads up", "Empty"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

func TestGalleryRenders(t *testing.T) {
	reg, err := theme.NewRegistry(assets.Themes())
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	r := theme.NewResolver(reg)
	theme.Enter(r.Resolve(theme.Inputs{Mode: theme.ModeLight}))
	g := &gallery.Gallery{Resolver: r}
	tt := ui.NewTester(func(c *ui.Context) { _ = g.View(c) }, 900, 1200)
	for _, want := range []string{"Buttons", "Text", "Inputs", "Tokens"} {
		if !tt.HasText(want) {
			t.Errorf("missing section %q", want)
		}
	}
	// One second so anything that animates settles without spinning the frame.
	time.Sleep(10 * time.Millisecond)
}
