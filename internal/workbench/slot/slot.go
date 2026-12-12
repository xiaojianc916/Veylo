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

type Cardinality struct {
	Kind Kind
	N    int
}

type Kind uint8

const (
	Many Kind = iota
	One
	Overflow
	PerKey
)

type Spec struct {
	Groups      []string
	Cardinality Cardinality
}

type Context struct {
	Thread    contract.ThreadID
	Workspace contract.WorkspaceID
	Values    map[string]string
}

func (c Context) Get(key string) string {
	if c.Values == nil {
		return ""
	}
	return c.Values[key]
}

type Contribution struct {
	ID     string
	Slot   contract.SlotID
	Group  string
	Rank   int
	When   string
	Source Source
	Render func(sc Context) ui.Element
	Data   any
	Key    string
	Title  string
	Icon   string

	when func(Context) bool
}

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
	report func(id string, d time.Duration)
	prefs  map[string]string
}

func New() *Registry {
	return &Registry{
		specs:  map[contract.SlotID]Spec{},
		bySlot: map[contract.SlotID][]Contribution{},
		seen:   map[string]contract.SlotID{},
	}
}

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

func (r *Registry) Freeze() {
	r.mu.Lock()
	r.frozen = true
	r.mu.Unlock()
}

func (r *Registry) Diagnostics() []Diagnostic {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]Diagnostic(nil), r.diags...)
}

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

func (r *Registry) Render(id contract.SlotID, ctx Context) []ui.Element {
	list := r.Contributions(id, ctx)
	out := make([]ui.Element, 0, len(list))
	for _, contrib := range list {
		if contrib.Render == nil {
			continue
		}
		out = append(out, r.RenderOne(contrib, ctx))
	}
	return out
}

func (r *Registry) ReportRender(report func(id string, d time.Duration)) {
	r.mu.Lock()
	r.report = report
	r.mu.Unlock()
}

func (r *Registry) RenderOne(contrib Contribution, ctx Context) ui.Element {
	if contrib.Render == nil {
		return ui.Element{}
	}
	r.mu.RLock()
	report := r.report
	r.mu.RUnlock()
	if report == nil {
		return contrib.Render(ctx)
	}
	start := time.Now()
	el := contrib.Render(ctx)
	if d := time.Since(start); d > 2*time.Millisecond {
		report(contrib.ID, d)
	}
	return el
}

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

func (r *Registry) PickKeyed(slotID contract.SlotID, list []Contribution, key string) []Contribution {
	chosen := r.preferred(string(slotID) + "/" + key)
	return TakeKeyed(preferredFirst(list, chosen), key)
}

func (r *Registry) Pick(slotID contract.SlotID, list []Contribution) []Contribution {
	chosen := r.preferred(string(slotID))
	shown, _ := Take(Cardinality{Kind: One}, preferredFirst(list, chosen))
	return shown
}
