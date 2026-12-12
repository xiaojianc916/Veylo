package theme

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/token"
)

func TestNestedScopeRestoresTheFrame(t *testing.T) {
	dark := &Resolved{Key: "dark", Tokens: &token.Set{Appearance: token.Dark}}
	page := &Resolved{Key: "page", Tokens: &token.Set{Appearance: token.Light}}

	Enter(dark)
	defer Exit()

	PushScope(page)
	if got := Current(); got != page {
		t.Fatalf("inside the page: %v", got)
	}
	PopScope()

	if got := Current(); got != dark {
		t.Fatalf("after the page: %v, want the frame's dark", got)
	}
}

func TestEnterRestoresTheStack(t *testing.T) {
	dark := &Resolved{Key: "dark", Tokens: &token.Set{Appearance: token.Dark}}
	page := &Resolved{Key: "page", Tokens: &token.Set{Appearance: token.Light}}

	Enter(dark)
	Enter(page)
	if got := Current(); got != page {
		t.Fatalf("inside the page: %v", got)
	}
	Exit()
	if got := Current(); got != dark {
		t.Fatalf("after the page: %v, want the frame's dark", got)
	}
	Exit()
}

func TestLaterRegionsKeepTheFrameTheme(t *testing.T) {
	dark := &Resolved{Key: "dark", Tokens: &token.Set{Appearance: token.Dark}}
	rev := ui.NewSignal(0)
	var seen []token.Appearance
	tt := ui.NewTester(func() {
		ui.Dynamic(func() {
			rev.Get()
			seen = append(seen, T().Appearance)
		})
	}, 100, 100)
	Enter(dark)
	tt.Frame()
	Exit()

	rev.Set(1)
	tt.Frame()

	if len(seen) < 2 {
		t.Fatalf("region ran %d times, want a rebuild", len(seen))
	}
	if got := seen[len(seen)-1]; got != token.Dark {
		t.Fatalf("rebuilt region drew %v, want dark", got)
	}
}
