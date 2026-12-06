package theme

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/token"
)

// Token access is scoped to the view build. mygo has no provide/inject style
// context values, so the stack lives here, reset at the start of every root
// frame. It is safe because frames build serially on the main thread and a
// scope never outlives the build that opened it.
//
// Components call T(c); nobody compares *ui.Theme pointers to identify a
// theme, which is the bug this replaces.
//
//archcheck:ui-thread-state
var uiScope = &scopeStack{}

type scopeStack struct {
	frames []*Resolved
	// saved holds the stack each Enter found; Exit restores the last.
	saved [][]*Resolved
}

// Enter begins a token scope with r at the bottom of the stack. A root view
// calls it once per frame, after resolving; a page nested in the frame, such
// as a bundled extension drawing its own surface, calls it too. Enter saves
// the stack it found and Exit restores it, so a nested scope never clears the
// frame's: everything built after the page, the shell's own bottom half
// included, would otherwise draw the neutral fallback set, a light input in a
// dark window.
func Enter(r *Resolved) {
	uiScope.saved = append(uiScope.saved, uiScope.frames)
	uiScope.frames = []*Resolved{}
	if r != nil {
		uiScope.frames = append(uiScope.frames, r)
	}
}

// Exit ends the scope Enter began, restoring the stack it found.
func Exit() {
	n := len(uiScope.saved)
	if n == 0 {
		uiScope.frames = nil
		return
	}
	uiScope.frames = uiScope.saved[n-1]
	uiScope.saved = uiScope.saved[:n-1]
}

// Current returns the innermost resolved theme, or nil outside a frame.
func Current() *Resolved {
	if n := len(uiScope.frames); n > 0 {
		return uiScope.frames[n-1]
	}
	return nil
}

// T returns the token set components must use. Outside a scope it returns a
// neutral light set rather than panicking, so a component tested on its own
// still draws something sensible.
func T(c *ui.Context) *token.Set {
	if r := Current(); r != nil && r.Tokens != nil {
		return r.Tokens
	}
	FallbackHits++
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

// fallbackTokens builds the neutral set used outside any scope.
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

// push and pop manage one local scope.
func push(r *Resolved) { uiScope.frames = append(uiScope.frames, r) }

func pop() {
	if n := len(uiScope.frames); n > 0 {
		uiScope.frames = uiScope.frames[:n-1]
	}
}

// Themed is the root wrapper for a resolved theme: it sets the native theme on
// c, enters the token scope, and builds children inside it.
//
// Root views use this once per frame; the returned element is the root.
func Themed(c *ui.Context, r *Resolved, children func()) ui.Element {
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
	return ui.Column(c).Children(children)
}

// Scope builds children under a local theme (a dark dock surface, a theme
// preview, an inverted toast), with both the native theme and the token stack
// switched for the duration of the build.
func Scope(c *ui.Context, r *Resolved, children func()) ui.Element {
	if c == nil || r == nil {
		if r == nil {
			children()
			return ui.Element{}
		}
		push(r)
		defer pop()
		children()
		return ui.Element{}
	}
	return ui.Themed(c, r.Native).Children(func() {
		push(r)
		defer pop()
		children()
	})
}

// BeginResolve is the per-frame entry point for a root view: resolve the
// inputs, set the native theme, and open the token scope. The caller must
// defer Exit.
func (res *Resolver) BeginResolved(c *ui.Context, in Inputs) *Resolved {
	r := res.Resolve(in)
	c.SetTheme(r.Native)
	Enter(r)
	return r
}

// ScopeResolved resolves in and builds children under it. It is the local
// counterpart of BeginResolved, for variant surfaces.
func (res *Resolver) ScopeResolved(c *ui.Context, in Inputs, children func()) ui.Element {
	r := res.Resolve(in)
	return Scope(c, r, children)
}

// ScopeLocal resolves a theme variant explicitly and builds children under it.
// Prefs come from c so accessibility preferences apply to previews too.
func (res *Resolver) ScopeLocal(c *ui.Context, id string, app token.Appearance, children func()) ui.Element {
	r := res.ResolvePreview(id, app, c.Preferences())
	return Scope(c, r, children)
}
