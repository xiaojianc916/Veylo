package theme

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/token"
)

// Token access is scoped to the view build. mygo has no provide/inject
// context values, so the stack lives here, reset at the start of every root
// frame; frames build serially on the main thread. Components call T(c) and
// never compare *ui.Theme pointers to identify a theme.
//
//archcheck:ui-thread-state
var uiScope = &scopeStack{}

type scopeStack struct {
	frames []*Resolved
	// saved holds the stack each Enter found; Exit restores the last.
	saved [][]*Resolved
	// settled is the theme regions made after the frame use. MyGo 1.0 builds
	// the body of a Dynamic, the branches of a Show and the rows of a For
	// later, when no Enter/Exit is on the stack, so the last resolved theme
	// has to outlive the frame or those regions draw the neutral fallback set
	// (the white cards inside a dark window).
	settled *Resolved
}

// Enter begins a token scope with r at the bottom of the stack. A root view
// calls it once per frame; a nested page that draws its own surface calls it
// too. Enter saves the stack it found and Exit restores it, so a nested scope
// never clears the frame's: everything built after the page would otherwise
// draw the neutral fallback set.
func Enter(r *Resolved) {
	uiScope.saved = append(uiScope.saved, uiScope.frames)
	uiScope.frames = nil
	if r != nil {
		uiScope.frames = append(uiScope.frames, r)
		uiScope.settled = r
	}
}

// Exit ends the scope Enter began, restoring the stack it found. The settled
// theme stays at the frame's, because regions built after the frame still need
// it; a nested Enter puts back the enclosing frame's theme instead.
func Exit() {
	n := len(uiScope.saved)
	if n == 0 {
		uiScope.frames = nil
		return
	}
	uiScope.frames = uiScope.saved[n-1]
	uiScope.saved = uiScope.saved[:n-1]
	if n := len(uiScope.frames); n > 0 {
		uiScope.settled = uiScope.frames[n-1]
	}
}

// Current returns the innermost resolved theme, or nil outside a frame.
func Current() *Resolved {
	if n := len(uiScope.frames); n > 0 {
		return uiScope.frames[n-1]
	}
	return nil
}

// T returns the token set components must use. Outside a scope it returns the
// theme the frame settled on, so a region built later still draws it; before
// any theme has been entered (a component tested on its own) it returns a
// neutral light set rather than panicking.
func T() *token.Set {
	if r := Current(); r != nil && r.Tokens != nil {
		return r.Tokens
	}
	if r := uiScope.settled; r != nil && r.Tokens != nil {
		return r.Tokens
	}
	FallbackHits++
	return fallbackTokens()
}

//archcheck:ui-thread-state
var fallback struct {
	once sync.Once
	set  *token.Set
}

// FallbackHits counts the frames that asked for tokens outside a scope. A
// frame that hits it draws the neutral light set. It is written and read on the
// UI thread only, like the fallback set itself.
//
// archcheck:ui-thread-state
var FallbackHits int

func fallbackTokens() *token.Set {
	fallback.once.Do(func() {
		neutral := &File{
			ID: "neutral", Name: "Neutral",
			Variants: map[string]VariantFile{
				"light": {}, "dark": {},
			},
		}
		set, err := buildSet(neutral, token.Light, token.Normal)
		if err != nil || set == nil {
			set = &token.Set{}
		}
		fallback.set = set
	})
	return fallback.set
}

// PushScope builds children under r for their duration, leaving the frame
// scope below it intact. A page that draws one surface of its own uses it
// instead of Enter, which begins a frame.
func PushScope(r *Resolved) { push(r) }

// PopScope ends the scope PushScope began.
func PopScope() { pop() }

func push(r *Resolved) {
	uiScope.frames = append(uiScope.frames, r)
	if r != nil {
		uiScope.settled = r
	}
}

func pop() {
	n := len(uiScope.frames)
	if n > 0 {
		uiScope.frames = uiScope.frames[:n-1]
	}
	// A preview or an inverted surface ends here: later regions go back to the
	// theme enclosing it, or to the frame's if the stack is now empty.
	if n = len(uiScope.frames); n > 0 {
		uiScope.settled = uiScope.frames[n-1]
	}
}

// Themed is the root wrapper for a resolved theme: it sets the native theme on
// c, enters the token scope, and builds children inside it.
//
// Root views use this once per frame; the returned element is the root.
func Themed(r *Resolved, children func()) ui.Element {
	c := ui.Current()
	if c == nil || r == nil {
		if r == nil {
			children()
			return ui.Element{}
		}
		Enter(r)
		defer Exit()
		children()
		return ui.Element{}
	}
	c.SetTheme(r.Native)
	Enter(r)
	defer Exit()
	return ui.Column().Children(children)
}

// Scope builds children under a local theme (a dark dock surface, a theme
// preview, an inverted toast), with both the native theme and the token stack
// switched for the duration of the build.
func Scope(r *Resolved, children func()) ui.Element {
	if r == nil {
		children()
		return ui.Element{}
	}
	// Outside a window (a unit test of the token stack) there is no native
	// theme to switch, so only the token scope opens.
	if !inWindow() {
		push(r)
		defer pop()
		children()
		return ui.Element{}
	}
	return ui.Themed(r.Native).Children(func() {
		push(r)
		defer pop()
		children()
	})
}

// inWindow reports whether a window's view is being made: ui.Current panics
// outside one, and a token-scope test runs there.
func inWindow() (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	_ = ui.Current()
	return true
}

// BeginResolve is the per-frame entry point for a root view: resolve the
// inputs, set the native theme, and open the token scope. The caller must
// defer Exit.
func (res *Resolver) BeginResolved(in Inputs) *Resolved {
	c := ui.Current()
	r := res.Resolve(in)
	c.SetTheme(r.Native)
	Enter(r)
	return r
}

// ScopeResolved resolves in and builds children under it, the local
// counterpart of BeginResolved.
func (res *Resolver) ScopeResolved(in Inputs, children func()) ui.Element {
	r := res.Resolve(in)
	return Scope(r, children)
}

// ScopeLocal resolves a theme variant explicitly and builds children under it.
// Prefs come from c so accessibility preferences apply to previews too.
func (res *Resolver) ScopeLocal(id string, app token.Appearance, children func()) ui.Element {
	// Preferences are read once, as the scope is made: they decide the
	// preview's contrast and motion, which a scope does not follow.
	r := res.ResolvePreview(id, app, ui.Untrack(func() ui.Preferences { return ui.Current().Preferences() }))
	return Scope(r, children)
}
