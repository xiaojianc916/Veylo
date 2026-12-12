package theme

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"veylo/internal/ui/token"
)

type Info struct {
	ID      string
	Name    string
	Builtin bool
	Light   bool
	Dark    bool
}

type Registry struct {
	mu    sync.RWMutex
	files map[string]*File
	order []string
	rev   uint64
}

func NewEmpty() *Registry {
	return &Registry{files: map[string]*File{}, rev: 1}
}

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

func (r *Registry) Get(id string) (*File, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	f, ok := r.files[id]
	return f, ok
}

func (r *Registry) Revision() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.rev
}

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

const DefaultThemeID = "veylo"
