// Package command is the single registry of user actions.
//
// The menu bar, the shortcuts, the palette, automation and plugins all name the
// same commands; a menu item projects a command rather than reimplementing it.
// Each command carries a When expression and accelerators, and the registry
// reports conflicts instead of letting one binding silently win.
package command

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"

	"veylo/internal/ui/icon"
	"veylo/internal/workbench/slot"
)

type Command struct {
	// ID is globally unique: <owner>.<name>, such as conversation.new.
	ID    string
	Title string
	// Detail and Keywords feed the palette's second line and search.
	Detail   string
	Keywords string
	Category string
	Icon     icon.Name
	// When is the same expression language slots use.
	When string
	// Keys are the accelerators, as "CmdOrCtrl+N" or "F2".
	Keys []string
	// Run runs on the UI thread and must not block.
	Run func(ctx context.Context, args Args) error

	when func(slot.Context) bool
}

// Args carries optional arguments, such as a thread ID from a plugin.
type Args struct {
	Values map[string]string
}

func (a Args) Get(key string) string {
	if a.Values == nil {
		return ""
	}
	return a.Values[key]
}

type KeyConflict struct {
	Accelerator string
	First       string
	Second      string
}

type Registry struct {
	mu        sync.RWMutex
	byID      map[string]*Command
	order     []string
	keys      map[string]string // accelerator (platform normalized) → command ID
	conflicts []KeyConflict
	frozen    bool
}

func New() *Registry {
	return &Registry{byID: map[string]*Command{}, keys: map[string]string{}}
}

// Add registers a command. Duplicate IDs and accelerators are errors; the
// conflict is recorded for the settings page.
func (r *Registry) Add(c Command) error {
	if c.ID == "" || c.Title == "" {
		return fmt.Errorf("command: ID and Title are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return fmt.Errorf("command %s: registry is frozen", c.ID)
	}
	if _, ok := r.byID[c.ID]; ok {
		return fmt.Errorf("command %s already registered", c.ID)
	}
	if c.When != "" {
		fn, err := slot.Compile(c.When)
		if err != nil {
			return fmt.Errorf("command %s: When: %w", c.ID, err)
		}
		c.when = fn
	}
	for _, accel := range c.Keys {
		norm := normalize(runtime.GOOS, accel)
		if norm == "" {
			continue
		}
		if other, taken := r.keys[norm]; taken && other != c.ID {
			r.conflicts = append(r.conflicts, KeyConflict{Accelerator: norm, First: other, Second: c.ID})
			continue
		}
		r.keys[norm] = c.ID
	}
	r.byID[c.ID] = &c
	r.order = append(r.order, c.ID)
	return nil
}

// Freeze makes the registry read-only. Plugin commands are added before the
// freeze, when the plugin is enabled.
func (r *Registry) Freeze() {
	r.mu.Lock()
	r.frozen = true
	r.mu.Unlock()
}

func (r *Registry) Lookup(id string) (Command, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.byID[id]
	if !ok {
		return Command{}, false
	}
	return *c, true
}

// Available returns the commands enabled in ctx, in registration order.
func (r *Registry) Available(ctx slot.Context) []Command {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Command, 0, len(r.order))
	for _, id := range r.order {
		c := r.byID[id]
		if c == nil {
			continue
		}
		if c.when != nil && !c.when(ctx) {
			continue
		}
		out = append(out, *c)
	}
	return out
}

// ForAccelerator returns the command bound to an accelerator on this platform.
func (r *Registry) ForAccelerator(accel string) (Command, bool) {
	r.mu.RLock()
	id, ok := r.keys[normalize(runtime.GOOS, accel)]
	r.mu.RUnlock()
	if !ok {
		return Command{}, false
	}
	return r.Lookup(id)
}

func (r *Registry) Invoke(ctx context.Context, id string, args Args) error {
	c, ok := r.Lookup(id)
	if !ok {
		return fmt.Errorf("command %s is not registered", id)
	}
	if c.Run == nil {
		return nil
	}
	return c.Run(ctx, args)
}

// SetKeys replaces a command's accelerators. It is allowed after Freeze
// because rebinding is a user setting, not a contribution; the binding and
// conflict tables are recomputed for every command.
func (r *Registry) SetKeys(id string, keys []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.byID[id]
	if !ok {
		return fmt.Errorf("command %s is not registered", id)
	}
	c.Keys = append([]string(nil), keys...)
	r.recomputeLocked()
	return nil
}

// recomputeLocked rebuilds the accelerator and conflict tables; the caller
// holds the write lock.
func (r *Registry) recomputeLocked() {
	r.keys = map[string]string{}
	r.conflicts = nil
	for _, id := range r.order {
		c := r.byID[id]
		for _, accel := range c.Keys {
			norm := normalize(runtime.GOOS, accel)
			if norm == "" {
				continue
			}
			if other, taken := r.keys[norm]; taken && other != id {
				r.conflicts = append(r.conflicts, KeyConflict{Accelerator: norm, First: other, Second: id})
				continue
			}
			r.keys[norm] = id
		}
	}
}

// Conflicts returns accelerator conflicts, sorted by accelerator.
func (r *Registry) Conflicts() []KeyConflict {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := append([]KeyConflict(nil), r.conflicts...)
	sort.Slice(out, func(i, j int) bool { return out[i].Accelerator < out[j].Accelerator })
	return out
}

// Bindings returns every bound accelerator, for the native menu.
func (r *Registry) Bindings() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string, len(r.keys))
	for k, v := range r.keys {
		out[k] = v
	}
	return out
}

// normalize canonicalizes an accelerator for a platform: CmdOrCtrl becomes Cmd
// on macOS and Ctrl elsewhere, Mod is the same, and the parts are sorted so
// Ctrl+Shift+P and Shift+Ctrl+P collide.
func normalize(goos, accel string) string {
	accel = strings.TrimSpace(accel)
	if accel == "" {
		return ""
	}
	parts := strings.Split(accel, "+")
	var mods, key []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		switch strings.ToLower(p) {
		case "cmdorctrl", "mod":
			if goos == "darwin" {
				mods = append(mods, "cmd")
			} else {
				mods = append(mods, "ctrl")
			}
		case "cmd", "command":
			mods = append(mods, "cmd")
		case "ctrl", "control":
			mods = append(mods, "ctrl")
		case "alt", "option":
			mods = append(mods, "alt")
		case "shift":
			mods = append(mods, "shift")
		default:
			key = append(key, strings.ToUpper(p))
		}
	}
	sort.Strings(mods)
	return strings.Join(append(mods, key...), "+")
}
