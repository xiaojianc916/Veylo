package theme

import (
	"testing"

	"poietica/internal/ui/token"
)

// TestNestedScopeRestoresTheFrame keeps a page's own scope from clearing the
// frame's. A settings page used to call Enter and Exit around its surface;
// everything built after it in the same frame, the shell's bottom half
// included, then drew the neutral fallback set, and the composer turned
// light inside a dark window on the way back from settings.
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

// TestEnterRestoresTheStack covers a page that begins a scope with Enter, as
// the bundled pages do: Exit puts back the stack it found rather than
// leaving the frame with none.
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
