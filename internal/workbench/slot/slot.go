// Package slot is the extension registry for the interface.
//
// A slot is a place an owning module declares (the sidebar, the composer
// toolbar, a dock panel). A contribution is what another module puts there.
// Ordering is deterministic: group order, then Rank, then source
// (builtin < bundled < plugin), then ID, so startup order never changes the
// interface.
package slot

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/contract"
)

// Source says who contributed. The registry fills it; a contributor cannot
// claim to be builtin.
type Source uint8

const (
	Builtin Source = iota
	Bundled
	Plugin
)

func (s Source) String() string {
	switch s {
	case Builtin:
		return "builtin"
	case Bundled:
		return "bundled"
	}
	return "plugin"
}

// Cardinality says how many contributions of a slot are shown.
type Cardinality struct {
	Kind Kind
	// N is the limit for Overflow.
	N int
}

type Kind uint8

const (
	// Many shows every contribution in order.
	Many Kind = iota
	// One shows only the highest priority contribution.
	One
	// Overflow shows the first N and collects the rest into a "more" menu.
	Overflow
	// PerKey shows one contribution per key, for renderers keyed by tool or
	// display kind.
	PerKey
)

type Spec struct {
	// Groups are the groups contributions may name, in display order. An
	// empty list allows only the default group.
	Groups      []string
	Cardinality Cardinality
}

// Context is the read-only information an owner passes to contributions. It is
// also what When expressions read: Values holds the same keys.
type Context struct {
	Thread    contract.ThreadID
	Workspace contract.WorkspaceID
	Values    map[string]string
}

// Get returns a context value, or "".
func (c Context) Get(key string) string {
	if c.Values == nil {
		return ""
	}
	return c.Values[key]
}

type Contribution struct {
	// ID is globally unique: <owner>.<name>.
	ID     string
	Slot   contract.SlotID
	Group  string
	Rank   int
	When   string
	Source Source
	// Render is the view for a render slot. Nil for data slots.
	Render func(c *ui.Context, sc Context) ui.Element
	// Data is the provider object for a data slot.
	Data any
	// Key names the contribution for PerKey slots and route pages, such as a
	// tool ID, a display kind or a path.
	Key string
	// Title is the tab or menu label a plugin contribution declares. Native
	// contributions draw their own label and leave it empty.
	Title string
	// Icon names a glyph for owners that draw a navigation row, such as the
	// settings sidebar. The owner interprets the name; the registry only
	// carries it.
	Icon string

	when func(Context) bool
}

// Diagnostic records why a contribution was rejected or a slot ignored.
type Diagnostic struct {
	Slot    contract.SlotID
	ID      string
	Message string
}

type Registry struct {
	mu     sync.RWMutex
	specs  map[contract.SlotID]Spec
	bySlot map[contract.SlotID][]Contribution
	seen   map[string]contract.SlotID
	frozen bool
	diags  []Diagnostic
	// report receives render timings over the dev threshold; nil disables it.
	report func(id string, d time.Duration)
	// prefs is the user's pick for an exclusive slot, keyed "slot" or
	// "slot/key" and mapped to a contribution ID (plan 4.8 rule 3).
	prefs map[string]string
}

func New() *Registry {
	return &Registry{
		specs:  map[contract.SlotID]Spec{},
		bySlot: map[contract.SlotID][]Contribution{},
		seen:   map[string]contract.SlotID{},
	}
}

// Declare registers a slot. Declaring the same ID twice is an error.
func (r *Registry) Declare(id contract.SlotID, spec Spec) error {
	if id == "" {
		return fmt.Errorf("slot: empty id")
	}
	if spec.Cardinality.Kind == Overflow && spec.Cardinality.N <= 0 {
		return fmt.Errorf("slot %s: Overflow needs a positive limit", id)
	}
	if len(spec.Groups) == 0 {
		spec.Groups = []string{contract.GroupMain}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.specs[id]; ok {
		return fmt.Errorf("slot %s already declared", id)
	}
	r.specs[id] = spec
	return nil
}

func (r *Registry) Spec(id contract.SlotID) (Spec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.specs[id]
	return s, ok
}

// Add registers a contribution. The first registration of an ID wins; later
// ones are rejected and reported.
func (r *Registry) Add(c Contribution) error {
	if c.ID == "" || c.Slot == "" {
		return fmt.Errorf("slot: contribution needs an ID and a slot")
	}
	r.mu.Lock()
	if r.frozen && c.Source != Plugin {
		r.mu.Unlock()
		return fmt.Errorf("slot %s: static registry is frozen", c.ID)
	}
	spec, declared := r.specs[c.Slot]
	if !declared {
		r.diags = append(r.diags, Diagnostic{Slot: c.Slot, ID: c.ID, Message: "slot is not declared"})
		r.mu.Unlock()
		return fmt.Errorf("slot %s: slot %s is not declared", c.ID, c.Slot)
	}
	if _, exists := r.seen[c.ID]; exists {
		r.diags = append(r.diags, Diagnostic{Slot: c.Slot, ID: c.ID, Message: "ID already registered"})
		r.mu.Unlock()
		return fmt.Errorf("slot: ID %s already registered", c.ID)
	}
	if c.Group == "" {
		c.Group = spec.Groups[0]
	}
	if !contains(spec.Groups, c.Group) {
		r.diags = append(r.diags, Diagnostic{Slot: c.Slot, ID: c.ID, Message: "unknown group " + c.Group})
		r.mu.Unlock()
		return fmt.Errorf("slot %s: group %q is not declared", c.ID, c.Group)
	}
	if c.When != "" {
		fn, err := Compile(c.When)
		if err != nil {
			r.diags = append(r.diags, Diagnostic{Slot: c.Slot, ID: c.ID, Message: "When: " + err.Error()})
			r.mu.Unlock()
			return fmt.Errorf("slot %s: %w", c.ID, err)
		}
		c.when = fn
	}
	r.seen[c.ID] = c.Slot
	r.bySlot[c.Slot] = append(r.bySlot[c.Slot], c)
	r.mu.Unlock()
	r.sort(c.Slot)
	return nil
}

// Remove unregisters a contribution, for plugin disable and uninstall.
func (r *Registry) Remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	slotID, ok := r.seen[id]
	if !ok {
		return
	}
	delete(r.seen, id)
	list := r.bySlot[slotID]
	for i, c := range list {
		if c.ID == id {
			r.bySlot[slotID] = append(list[:i], list[i+1:]...)
			break
		}
	}
}

// Freeze closes the static registry. Plugin contributions may still be added
// and removed; everything else is fixed.
func (r *Registry) Freeze() {
	r.mu.Lock()
	r.frozen = true
	r.mu.Unlock()
}

// Diagnostics returns the rejected contributions and their reasons.
func (r *Registry) Diagnostics() []Diagnostic {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]Diagnostic(nil), r.diags...)
}

// Contributions returns the contributions of a slot that pass their When
// expression, in draw order. The slice is a copy: callers may hold it after
// plugin changes.
func (r *Registry) Contributions(id contract.SlotID, ctx Context) []Contribution {
	r.mu.RLock()
	list := r.bySlot[id]
	out := make([]Contribution, 0, len(list))
	for _, c := range list {
		if c.when == nil || c.when(ctx) {
			out = append(out, c)
		}
	}
	r.mu.RUnlock()
	return out
}

// Render builds the render contributions of a slot. The caller decides how to
// lay them out; this is the common case of a vertical list.
func (r *Registry) Render(c *ui.Context, id contract.SlotID, ctx Context) []ui.Element {
	list := r.Contributions(id, ctx)
	out := make([]ui.Element, 0, len(list))
	for _, contrib := range list {
		if contrib.Render == nil {
			continue
		}
		out = append(out, r.RenderOne(c, contrib, ctx))
	}
	return out
}

// ReportRender installs the dev-only reporter for a render contribution that
// takes too long. Plan 4.8 requires render contributions to be pure views; a
// slow one is almost always IO or plugin work on the UI thread.
func (r *Registry) ReportRender(report func(id string, d time.Duration)) {
	r.mu.Lock()
	r.report = report
	r.mu.Unlock()
}

// RenderOne runs one contribution's Render, reporting it once it exceeds the
// dev threshold. It returns a zero element for a data contribution.
func (r *Registry) RenderOne(c *ui.Context, contrib Contribution, ctx Context) ui.Element {
	if contrib.Render == nil {
		return ui.Element{}
	}
	r.mu.RLock()
	report := r.report
	r.mu.RUnlock()
	if report == nil {
		return contrib.Render(c, ctx)
	}
	start := time.Now()
	el := contrib.Render(c, ctx)
	if d := time.Since(start); d > 2*time.Millisecond {
		report(contrib.ID, d)
	}
	return el
}

// Take applies a cardinality to an ordered contribution list, returning the
// visible ones and the overflow. `One` keeps the highest priority (the first).
func Take(k Cardinality, list []Contribution) (shown, overflow []Contribution) {
	switch k.Kind {
	case One:
		if len(list) == 0 {
			return nil, nil
		}
		return list[:1], list[1:]
	case Overflow:
		if len(list) <= k.N {
			return list, nil
		}
		return list[:k.N], list[k.N:]
	}
	return list, nil
}

// sort keeps a slot in draw order. Groups follow the declaration order, then
// Rank, then source, then ID.
func (r *Registry) sort(id contract.SlotID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	spec := r.specs[id]
	list := r.bySlot[id]
	groupRank := func(g string) int {
		for i, want := range spec.Groups {
			if want == g {
				return i
			}
		}
		return len(spec.Groups)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if ga, gb := groupRank(a.Group), groupRank(b.Group); ga != gb {
			return ga < gb
		}
		if a.Rank != b.Rank {
			return a.Rank < b.Rank
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return strings.Compare(a.ID, b.ID) < 0
	})
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func ContextFrom(thread contract.ThreadID, workspace contract.WorkspaceID, values map[string]string) Context {
	return Context{Thread: thread, Workspace: workspace, Values: values}
}

// TakeKeyed selects the highest-priority contribution for a PerKey slot: an
// exact key wins, and a contribution keyed "*" is the fallback. The plan's
// per-tool renderer slot uses this so a tool with no renderer gets the default.
func TakeKeyed(list []Contribution, key string) []Contribution {
	for _, c := range list {
		if c.Key == key {
			return []Contribution{c}
		}
	}
	for _, c := range list {
		if c.Key == "*" {
			return []Contribution{c}
		}
	}
	return nil
}

// SetPreferences replaces the user's picks for exclusive slots. A key is a slot
// ID for a One slot, or "slotID/key" for a PerKey slot; the value is the
// contribution ID that should win. Unknown IDs simply fall back to the
// deterministic order, so a stale preference never hides a working slot.
func (r *Registry) SetPreferences(prefs map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prefs = map[string]string{}
	for k, v := range prefs {
		if k != "" && v != "" {
			r.prefs[k] = v
		}
	}
}

func (r *Registry) preferred(key string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.prefs[key]
}

// preferredFirst moves the chosen contribution to the front. A preference for
// an ID that is not present leaves the list alone.
func preferredFirst(list []Contribution, id string) []Contribution {
	if id == "" {
		return list
	}
	for i, c := range list {
		if c.ID != id {
			continue
		}
		out := make([]Contribution, 0, len(list))
		out = append(out, c)
		out = append(out, list[:i]...)
		out = append(out, list[i+1:]...)
		return out
	}
	return list
}

// PickKeyed is TakeKeyed with the user's preference applied: an explicit pick
// for this slot and key wins, then the deterministic per-key order.
func (r *Registry) PickKeyed(slotID contract.SlotID, list []Contribution, key string) []Contribution {
	chosen := r.preferred(string(slotID) + "/" + key)
	return TakeKeyed(preferredFirst(list, chosen), key)
}

// Pick applies a One slot's cardinality with the user's preference.
func (r *Registry) Pick(slotID contract.SlotID, list []Contribution) []Contribution {
	chosen := r.preferred(string(slotID))
	shown, _ := Take(Cardinality{Kind: One}, preferredFirst(list, chosen))
	return shown
}
