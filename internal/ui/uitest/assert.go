// Package uitest holds the assertions the UI tests share. The MyGo 1.0 model
// reports its mistakes at run time, not at compile time, so a test that only
// checks text can pass while a signal read sits outside every binding.
package uitest

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Clean fails the test when the frames it ran broke the retained model: a
// signal read in a view body, a signal written outside a handler, or a Watch
// that returned before it read anything (and so never runs again). It is the
// run-time counterpart of `go tool mygo vet`.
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

// New makes a Tester whose frames are checked against the retained model when
// the test ends. UI tests use it instead of ui.NewTester so a violation fails
// the test that caused it, not some later one.
func New(t testing.TB, view func(), width, height float32) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(view, width, height)
	t.Cleanup(func() { Clean(t, tt) })
	return tt
}
