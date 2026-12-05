package theme

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"poietica/internal/ui/token"
)

// Info describes a registered theme for the appearance settings page.
type Info struct {
	ID      string
	Name    string
	Builtin bool
	Light   bool
	Dark    bool
}

// Registry holds loaded themes. Built-in themes come from the embedded assets;
// installed themes are added at startup and when the user installs one.
type Registry struct {
	mu    sync.RWMutex
	files map[string]*File
	order []string
	rev   uint64
}

// NewEmpty returns an empty registry, for tests and for the headless
// integration tests that build a registry of their own.
func NewEmpty() *Registry {
	return &Registry{files: map[string]*File{}, rev: 1}
}

// NewRegistry loads the built-in themes from fsys (the embedded assets
// directory) and returns a registry. A broken built-in is a build error and
// fails loudly rather than being skipped.
func NewRegistry(fsys fs.FS) (*Registry, error) {
	r := &Registry{files: map[string]*File{}, rev: 1}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("theme: read built-ins: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, fmt.Errorf("theme: read %s: %w", e.Name(), err)
		}
		f, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("theme: %s: %w", e.Name(), err)
		}
		f.builtin = true
		r.files[f.ID] = f
		r.order = append(r.order, f.ID)
	}
	if len(r.files) == 0 {
		return nil, fmt.Errorf("theme: no built-in themes")
	}
	r.rev++
	return r, nil
}

// Add installs or replaces a theme. A theme with the same ID as a built-in is
// rejected: built-ins are the fallback and must not be shadowed.
func (r *Registry) Add(f *File) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.files[f.ID]; ok && existing.builtin {
		return fmt.Errorf("theme %q: id is reserved by a built-in theme", f.ID)
	}
	if _, ok := r.files[f.ID]; !ok {
		r.order = append(r.order, f.ID)
	}
	r.files[f.ID] = f
	r.rev++
	return nil
}

// Remove deletes a theme by ID. Built-ins cannot be removed.
func (r *Registry) Remove(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	f, ok := r.files[id]
	if !ok {
		return nil
	}
	if f.builtin {
		return fmt.Errorf("theme %q: built-ins cannot be removed", id)
	}
	delete(r.files, id)
	for i, v := range r.order {
		if v == id {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	r.rev++
	return nil
}

// Get returns a theme by ID.
func (r *Registry) Get(id string) (*File, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	f, ok := r.files[id]
	return f, ok
}

// Revision changes whenever a theme is added or removed; resolvers include it
// in their cache key.
func (r *Registry) Revision() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.rev
}

// List returns every theme, built-ins first in registration order, then the
// installed ones sorted by name.
func (r *Registry) List() []Info {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Info, 0, len(r.files))
	for _, id := range r.order {
		f := r.files[id]
		if f == nil {
			continue
		}
		apps := f.Appearances()
		out = append(out, Info{
			ID: f.ID, Name: f.Name, Builtin: f.builtin,
			Light: containsAppearance(apps, token.Light),
			Dark:  containsAppearance(apps, token.Dark),
		})
	}
	return out
}

func containsAppearance(list []token.Appearance, want token.Appearance) bool {
	for _, a := range list {
		if a == want {
			return true
		}
	}
	return false
}

// fallbackFor returns the theme to use when id is unknown or lacks app:
// the built-in with that appearance, preferring "poietica".
func (r *Registry) fallbackFor(id string, app token.Appearance) *File {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if f, ok := r.files[id]; ok {
		if _, ok := f.Variant(app); ok {
			return f
		}
	}
	if f, ok := r.files[DefaultThemeID]; ok {
		if _, ok := f.Variant(app); ok {
			return f
		}
	}
	ids := make([]string, 0, len(r.files))
	for k := range r.files {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	for _, k := range ids {
		f := r.files[k]
		if _, ok := f.Variant(app); ok {
			return f
		}
	}
	return nil
}

// DefaultThemeID is the built-in theme used when a setting names no theme.
const DefaultThemeID = "poietica"
