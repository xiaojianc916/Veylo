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
	ID       string
	Title    string
	Detail   string
	Keywords string
	Category string
	Icon     icon.Name
	When     string
	Keys     []string
	Run      func(ctx context.Context, args Args) error

	when func(slot.Context) bool
}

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
	keys      map[string]string
	conflicts []KeyConflict
	frozen    bool
}

func New() *Registry {
	return &Registry{byID: map[string]*Command{}, keys: map[string]string{}}
}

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

func (r *Registry) Conflicts() []KeyConflict {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := append([]KeyConflict(nil), r.conflicts...)
	sort.Slice(out, func(i, j int) bool { return out[i].Accelerator < out[j].Accelerator })
	return out
}

func (r *Registry) Bindings() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string, len(r.keys))
	for k, v := range r.keys {
		out[k] = v
	}
	return out
}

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
