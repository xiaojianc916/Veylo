package uitest

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func Clean(t testing.TB, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("signal writes outside a handler: %v", w)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("watches that return before reading a signal: %v", e)
	}
}

func New(t testing.TB, view func(), width, height float32) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(view, width, height)
	t.Cleanup(func() { Clean(t, tt) })
	return tt
}
