package theme

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"veylo/internal/ui/token"
)

//archcheck:ui-thread-state
var uiScope = &scopeStack{}

type scopeStack struct {
	frames  []*Resolved
	saved   [][]*Resolved
	settled *Resolved
}

// Enter saves the stack it found and Exit restores it, so a nested page's scope
// never clears the frame's: everything built after the page would otherwise draw
// the neutral fallback set.
func Enter(r *Resolved) {
	uiScope.saved = append(uiScope.saved, uiScope.frames)
	uiScope.frames = nil
	if r != nil {
		uiScope.frames = append(uiScope.frames, r)
		uiScope.settled = r
	}
}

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

func Current() *Resolved {
	if n := len(uiScope.frames); n > 0 {
		return uiScope.frames[n-1]
	}
	return nil
}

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

func PushScope(r *Resolved) { push(r) }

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
	if n = len(uiScope.frames); n > 0 {
		uiScope.settled = uiScope.frames[n-1]
	}
}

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

func Scope(r *Resolved, children func()) ui.Element {
	if r == nil {
		children()
		return ui.Element{}
	}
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

func inWindow() (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	_ = ui.Current()
	return true
}

func (res *Resolver) BeginResolved(in Inputs) *Resolved {
	c := ui.Current()
	r := res.Resolve(in)
	c.SetTheme(r.Native)
	Enter(r)
	return r
}

func (res *Resolver) ScopeResolved(in Inputs, children func()) ui.Element {
	r := res.Resolve(in)
	return Scope(r, children)
}

func (res *Resolver) ScopeLocal(id string, app token.Appearance, children func()) ui.Element {
	r := res.ResolvePreview(id, app, ui.Untrack(func() ui.Preferences { return ui.Current().Preferences() }))
	return Scope(r, children)
}
