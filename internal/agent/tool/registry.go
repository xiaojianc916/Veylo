package tool

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"

	"veylo/internal/kit/errs"
)

type Registry struct {
	mu    sync.RWMutex
	byID  map[ID]Tool
	order []ID
}

func NewRegistry() *Registry { return &Registry{byID: map[ID]Tool{}} }

// Add registers a tool. Duplicate canonical IDs are rejected; the first one
// wins so a plugin cannot replace a builtin.
func (r *Registry) Add(t Tool) error {
	spec := t.Spec()
	if spec.ID == "" {
		return errs.Newf(errs.ErrInvalid, "tool has no canonical ID")
	}
	if len(strings.Split(string(spec.ID), "/")) < 2 {
		return errs.Newf(errs.ErrInvalid, "tool %s: canonical ID needs a source", spec.ID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byID[spec.ID]; exists {
		return errs.Newf(errs.ErrExists, "tool %s", spec.ID)
	}
	r.byID[spec.ID] = t
	r.order = append(r.order, spec.ID)
	return nil
}

func (r *Registry) Get(id ID) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.byID[id]
	return t, ok
}

// Remove unregisters a tool. The plugin host calls it when a plugin is
// disabled or unloaded, so the next turn's frozen set no longer contains it.
func (r *Registry) Remove(id ID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byID[id]; !ok {
		return
	}
	delete(r.byID, id)
	for i, existing := range r.order {
		if existing == id {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
}

// All returns every tool, in registration order.
func (r *Registry) All() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Tool, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.byID[id])
	}
	return out
}

func (r *Registry) IDs() []ID {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]ID(nil), r.order...)
}

type Entry struct {
	Tool      Tool
	Canonical ID
	Model     string
	Deferred  bool
	Spec      Spec
}

// ToolSet is the frozen set of tools for one turn: canonical IDs and
// model-facing names, stable for the whole turn and recorded in turn.started.
type ToolSet struct {
	Entries []Entry
	digest  string
	byModel map[string]Entry
}

// Resolve builds a ToolSet from the registry, apply allow/deny globs on
// canonical IDs (deny wins), and assign conflict-free model names.
func Resolve(r *Registry, allow, deny []ID) *ToolSet {
	tools := r.All()
	sort.Slice(tools, func(i, j int) bool { return tools[i].Spec().ID < tools[j].Spec().ID })

	var entries []Entry
	for _, t := range tools {
		spec := t.Spec()
		if !allowed(spec.ID, allow, deny) {
			continue
		}
		entries = append(entries, Entry{
			Tool: t, Canonical: spec.ID, Model: ModelName(spec.ID),
			Deferred: spec.Deferred, Spec: spec,
		})
	}
	assignNames(entries)
	return NewToolSet(entries)
}

// NewToolSet freezes an already named entry list. The runtime uses it after
// filtering out tools whose schema the model cannot express.
func NewToolSet(entries []Entry) *ToolSet {
	set := &ToolSet{Entries: entries, byModel: map[string]Entry{}}
	for _, e := range entries {
		set.byModel[e.Model] = e
	}
	sum := sha256.New()
	for _, e := range entries {
		fmt.Fprintf(sum, "%s=%s\n", e.Canonical, e.Model)
	}
	set.digest = hex.EncodeToString(sum.Sum(nil))[:16]
	return set
}

// allowed applies the allow and deny lists; deny always wins.
func allowed(id ID, allow, deny []ID) bool {
	for _, pattern := range deny {
		if matchGlob(string(pattern), string(id)) {
			return false
		}
	}
	if len(allow) == 0 {
		return true
	}
	for _, pattern := range allow {
		if matchGlob(string(pattern), string(id)) {
			return true
		}
	}
	return false
}

// assignNames resolves conflicts: a builtin keeps its name, and every
// non-builtin in a conflict gets a hash suffix, on both sides, so the result
// never depends on registration order.
func assignNames(entries []Entry) {
	builtins := map[string]bool{}
	for _, e := range entries {
		if strings.HasPrefix(string(e.Canonical), "builtin/") {
			builtins[ModelName(e.Canonical)] = true
		}
	}
	groups := map[string][]int{}
	for i := range entries {
		groups[entries[i].Model] = append(groups[entries[i].Model], i)
	}
	for name, idxs := range groups {
		if len(idxs) == 1 && !(builtins[name] && !strings.HasPrefix(string(entries[idxs[0]].Canonical), "builtin/")) {
			continue
		}
		for _, i := range idxs {
			if strings.HasPrefix(string(entries[i].Canonical), "builtin/") {
				continue // a builtin never yields its name
			}
			entries[i].Model = capName(entries[i].Model+"_"+hashSuffix(entries[i].Canonical, 6), entries[i].Canonical)
		}
	}
}

// Digest identifies the set for turn.started. Turns record only the digest
// when it has not changed.
func (t *ToolSet) Digest() string { return t.digest }

func (t *ToolSet) Lookup(model string) (Entry, bool) {
	e, ok := t.byModel[model]
	return e, ok
}

func (t *ToolSet) Models() []string {
	out := make([]string, 0, len(t.Entries))
	for _, e := range t.Entries {
		out = append(out, e.Model)
	}
	return out
}

// Search matches deferred tools by model name, canonical ID and description.
func (t *ToolSet) Search(query string, limit int) []DeferredTool {
	q := strings.ToLower(strings.TrimSpace(query))
	if limit <= 0 {
		limit = 12
	}
	var out []DeferredTool
	for _, e := range t.Entries {
		if !e.Deferred {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Model+" "+string(e.Canonical)+" "+e.Spec.Description), q) {
			continue
		}
		out = append(out, DeferredTool{
			Model: e.Model, Canonical: e.Canonical,
			Description: e.Spec.Description, Schema: e.Spec.Schema,
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (t *ToolSet) Active() []Entry {
	var out []Entry
	for _, e := range t.Entries {
		if !e.Deferred {
			out = append(out, e)
		}
	}
	return out
}
