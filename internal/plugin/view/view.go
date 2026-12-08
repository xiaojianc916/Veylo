// Package view turns plugin contributions into widgets. It is the one package
// that knows both the plugin host and the design system (plan §6.2): it draws a
// declarative sdk/uischema tree with tokens and components, and keeps panels as
// snapshots so plugin code never runs in a frame (plan §4.9).
package view

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	sdk "veylo/sdk/api"
	"veylo/sdk/uischema"
)

// SlowRender is when a panel starts showing its progress bar. The old tree
// stays readable underneath while the plugin works.
const SlowRender = 300 * time.Millisecond

// ChangeDebounce coalesces typing before an onChange call reaches the plugin.
const ChangeDebounce = 150 * time.Millisecond

// MaxFailures pauses a panel after that many consecutive failures, so a broken
// plugin stops re-rendering on every frame.
const MaxFailures = 3

// PanelDeadline bounds one render or action. The plan's default is five
// seconds; a plugin that has not answered by then shows an error and a retry.
const PanelDeadline = 5 * time.Second

// PanelSource renders plugin panels. host.Host implements it; tests fake it so
// the snapshot rules can be checked without a wasm runtime.
type PanelSource interface {
	RenderPanel(ctx context.Context, pluginID, panel string, form map[string]string) (sdk.PanelResult, error)
	PanelAction(ctx context.Context, pluginID string, req sdk.PanelActionRequest) (sdk.PanelResult, error)
}

type Options struct {
	// Host is the plugin host panels render through.
	Host PanelSource
	// Post runs fn on the UI thread. Nil runs it inline, which is what tests do.
	Post func(fn func())
	// Run starts a background job. Nil runs it on a new goroutine; tests run it
	// inline so results are visible when Action returns.
	Run func(fn func())
	// Now is the clock used for the slow-render threshold.
	Now func() time.Time
	// OnChanged runs after the model changed something a frame should redraw,
	// such as an action being dispatched or a paused panel retried.
	OnChanged func()
}

// Form holds the values the user typed into a panel, keyed by node ID. The
// host owns them: typing never calls the plugin, only an action does.
//
// The signals are what the widgets edit, on the UI thread. The values map is
// the snapshot a plugin call reads from another goroutine, kept in step by the
// controls' OnChange handlers and by SetText and SetChecked.
type Form struct {
	mu       sync.Mutex
	text     map[string]*ui.Signal[string]
	checks   map[string]*ui.Signal[bool]
	snapshot map[string]string
}

// NewForm returns an empty form.
func NewForm() *Form {
	return &Form{
		text:     map[string]*ui.Signal[string]{},
		checks:   map[string]*ui.Signal[bool]{},
		snapshot: map[string]string{},
	}
}

func newForm() *Form { return NewForm() }

// Text returns the signal behind a text node, created from the node's default
// the first time, or from a value set before it was made.
func (f *Form) Text(n uischema.Node) *ui.Signal[string] {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sig, ok := f.text[n.ID]; ok {
		return sig
	}
	value, seen := f.snapshot[n.ID]
	if !seen {
		value = n.Value
	}
	sig := ui.NewSignal(value)
	f.text[n.ID] = sig
	f.snapshot[n.ID] = value
	return sig
}

// Checked returns the signal behind a checkbox, created from the node's
// default the first time.
func (f *Form) Checked(n uischema.Node) *ui.Signal[bool] {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sig, ok := f.checks[n.ID]; ok {
		return sig
	}
	value, seen := f.snapshot[n.ID]
	checked := n.Checked
	if seen {
		checked = value == "true"
	}
	sig := ui.NewSignal(checked)
	f.checks[n.ID] = sig
	f.snapshot[n.ID] = checkedValue(checked)
	return sig
}

// SetText records a text value from code, as a plugin default or a test.
func (f *Form) SetText(n uischema.Node, value string) {
	f.Text(n).Set(value)
	f.mu.Lock()
	f.snapshot[n.ID] = value
	f.mu.Unlock()
}

// SetChecked records a checkbox value from code.
func (f *Form) SetChecked(n uischema.Node, checked bool) {
	f.Checked(n).Set(checked)
	f.mu.Lock()
	f.snapshot[n.ID] = checkedValue(checked)
	f.mu.Unlock()
}

// syncText copies a text signal's value into the plugin-facing snapshot after
// the user typed. It runs on the UI thread, from the control's OnChange.
func (f *Form) syncText(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sig, ok := f.text[id]; ok {
		f.snapshot[id] = sig.Peek()
	}
}

// syncCheck copies a checkbox signal's value into the snapshot.
func (f *Form) syncCheck(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sig, ok := f.checks[id]; ok {
		f.snapshot[id] = checkedValue(sig.Peek())
	}
}

// setValue records a value for a node, updating its widget if it has one.
func (f *Form) setValue(id, value string) {
	f.mu.Lock()
	f.snapshot[id] = value
	sig := f.text[id]
	f.mu.Unlock()
	if sig != nil {
		sig.Set(value)
	}
}

func checkedValue(checked bool) string {
	if checked {
		return "true"
	}
	return "false"
}

func (f *Form) values() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]string, len(f.snapshot))
	for id, v := range f.snapshot {
		out[id] = v
	}
	return out
}

type Panel struct {
	PluginID string
	ID       string
	Title    string
	Root     uischema.Node
	Form     *Form

	loaded  bool
	loading bool
	since   time.Time
	err     string
	// notice is a non-fatal validation or truncation report; it survives a
	// successful render so the user sees that the tree was cut down.
	notice   string
	failures int
	paused   bool
	// lastInvalidate and pendingInvalidate rate-limit panel_invalidate to ten
	// renders a second per panel, coalescing the rest.
	lastInvalidate    time.Time
	pendingInvalidate bool
	// changeTimers debounces onChange per node; pendingNode remembers the
	// latest change to run when an in-flight render finishes.
	changeTimers  map[string]*time.Timer
	pendingChange *uischema.Node
	// generation drops a result that arrived after a newer request.
	generation int
}

// Snapshot is the immutable part of a panel a frame reads.
type Snapshot struct {
	Title   string
	Root    uischema.Node
	Loading bool
	// Slow is true once loading has passed the progress threshold.
	Slow   bool
	Err    string
	Notice string
	// Paused is set after repeated failures; the panel shows a retry control.
	Paused bool
}

type Model struct {
	host     PanelSource
	post     func(func())
	run      func(fn func())
	now      func() time.Time
	onChange func()

	// revision wakes the panels' dynamic bodies: it changes whenever a
	// snapshot does, so a panel redraws without the window rebuilding its view.
	revision *ui.Signal[int]

	mu     sync.Mutex
	panels map[string]*Panel
}

func New(o Options) *Model {
	m := &Model{
		host: o.Host, post: o.Post, run: o.Run, now: o.Now, onChange: o.OnChanged,
		revision: ui.NewSignal(0),
		panels:   map[string]*Panel{},
	}
	if m.post == nil {
		m.post = func(fn func()) { fn() }
	}
	if m.run == nil {
		m.run = func(fn func()) { go fn() }
	}
	if m.now == nil {
		m.now = time.Now
	}
	return m
}

func (m *Model) changed() {
	if m.onChange != nil {
		m.onChange()
	}
}

// revise wakes the panels reading the model, on the UI thread: a call may set
// a panel's snapshot from the plugin host's goroutine.
func (m *Model) revise() {
	m.post(m.bumpRevision)
}

func (m *Model) bumpRevision() {
	m.revision.Update(func(n int) int { return n + 1 })
}

// Key names a panel: <plugin>/<panel>.
func Key(pluginID, panelID string) string { return pluginID + "/" + panelID }

// Open registers a panel and starts its first render.
func (m *Model) Open(pluginID, panelID string) *Panel {
	key := Key(pluginID, panelID)
	m.mu.Lock()
	p, ok := m.panels[key]
	if !ok {
		p = &Panel{PluginID: pluginID, ID: panelID, Form: newForm()}
		m.panels[key] = p
	}
	m.mu.Unlock()
	if !ok {
		m.Reload(key)
	}
	return p
}

func (m *Model) Panel(key string) (*Panel, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.panels[key]
	return p, ok
}

// Snapshot returns what a frame draws. It never calls the plugin.
func (m *Model) Snapshot(key string) Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.panels[key]
	if !ok {
		return Snapshot{}
	}
	s := Snapshot{
		Title: p.Title, Root: p.Root, Err: p.err, Notice: p.notice, Paused: p.paused,
	}
	if p.loading {
		s.Loading = true
		s.Slow = m.now().Sub(p.since) >= SlowRender
	}
	return s
}

func (m *Model) Reload(key string) {
	m.mu.Lock()
	p, ok := m.panels[key]
	if !ok || p.paused {
		m.mu.Unlock()
		return
	}
	p.loading = true
	p.since = m.now()
	p.err = ""
	p.generation++
	gen := p.generation
	pluginID, panelID := p.PluginID, p.ID
	m.mu.Unlock()
	m.revise()

	m.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), PanelDeadline)
		defer cancel()
		res, err := m.host.RenderPanel(ctx, pluginID, panelID, m.formValues(key))
		m.post(func() { m.finish(key, gen, res, err) })
	})
}

func (m *Model) Change(key string, node uischema.Node) {
	m.mu.Lock()
	p, ok := m.panels[key]
	if !ok || p.paused {
		m.mu.Unlock()
		return
	}
	if p.changeTimers == nil {
		p.changeTimers = map[string]*time.Timer{}
	}
	if timer := p.changeTimers[node.ID]; timer != nil {
		timer.Stop()
	}
	n := node
	p.changeTimers[node.ID] = time.AfterFunc(ChangeDebounce, func() {
		m.Action(key, n.ID, n)
	})
	m.mu.Unlock()
}

func (m *Model) Action(key, nodeID string, node uischema.Node) {
	m.mu.Lock()
	p, ok := m.panels[key]
	if !ok || p.paused {
		m.mu.Unlock()
		return
	}
	if p.loading {
		// One call in flight, one latest pending: typing cannot start a
		// second plugin call while the first is still running.
		n := node
		p.pendingChange = &n
		m.mu.Unlock()
		return
	}
	req := actionRequest(panelID(p), node, nodeID, p.Form.values())
	p.loading = true
	p.since = m.now()
	p.err = ""
	p.generation++
	gen := p.generation
	pluginID := p.PluginID
	m.mu.Unlock()
	m.revise()

	m.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), PanelDeadline)
		defer cancel()
		res, err := m.host.PanelAction(ctx, pluginID, req)
		m.post(func() { m.finish(key, gen, res, err) })
	})
}

func (m *Model) Retry(key string) {
	m.mu.Lock()
	if p, ok := m.panels[key]; ok {
		p.paused = false
		p.failures = 0
		p.err = ""
		p.notice = ""
	}
	m.mu.Unlock()
	m.revise()
	m.Reload(key)
}

// Invalidate is the panel_invalidate host function's target: the plugin asked
// for a re-render, which is coalesced with any render already in flight.
func (m *Model) Invalidate(pluginID, panelID string) {
	key := Key(pluginID, panelID)
	m.mu.Lock()
	p, ok := m.panels[key]
	inFlight := ok && p.loading
	m.mu.Unlock()
	if !ok {
		return
	}
	if !inFlight {
		now := m.now()
		if now.Sub(p.lastInvalidate) < 100*time.Millisecond {
			m.mu.Lock()
			p.pendingInvalidate = true
			m.mu.Unlock()
			return
		}
	}
	if inFlight {
		// The in-flight result is newer than what the plugin just changed;
		// remember one trailing render instead of queueing every call.
		m.mu.Lock()
		p.pendingInvalidate = true
		m.mu.Unlock()
		return
	}
	m.mu.Lock()
	p.lastInvalidate = m.now()
	m.mu.Unlock()
	m.Reload(key)
}

// SetForm records a typed value without calling the plugin.
func (m *Model) SetForm(key, nodeID, value string) {
	m.mu.Lock()
	p, ok := m.panels[key]
	m.mu.Unlock()
	if !ok {
		return
	}
	p.Form.setValue(nodeID, value)
}

func (m *Model) finish(key string, gen int, res sdk.PanelResult, err error) {
	m.mu.Lock()
	p, ok := m.panels[key]
	if !ok || p.generation != gen {
		m.mu.Unlock()
		return
	}
	p.loading = false
	trailing := p.pendingInvalidate
	p.pendingInvalidate = false
	var pending *uischema.Node
	if p.pendingChange != nil {
		n := *p.pendingChange
		pending = &n
		p.pendingChange = nil
	}
	if err != nil {
		p.err = err.Error()
		p.notice = ""
		p.failures++
		if p.failures >= MaxFailures {
			p.paused = true
			trailing = false
		}
		m.mu.Unlock()
		m.bumpRevision()
		if trailing && !p.paused {
			m.Reload(key)
		}
		if pending != nil {
			m.Action(key, pending.ID, *pending)
		}
		return
	}
	if strings.TrimSpace(res.Title) != "" {
		p.Title = res.Title
	}
	root, problems := uischema.Validate(res.Root)
	if len(problems) > 0 {
		p.notice = problems[0]
	} else {
		p.notice = ""
	}
	p.Root = root
	p.loaded = true
	p.failures = 0
	p.err = ""
	m.mu.Unlock()
	m.bumpRevision()
	if trailing {
		m.Reload(key)
	}
	if pending != nil {
		m.Action(key, pending.ID, *pending)
	}
}

func (m *Model) formValues(key string) map[string]string {
	m.mu.Lock()
	p, ok := m.panels[key]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return p.Form.values()
}

func panelID(p *Panel) string { return p.ID }

func actionRequest(panelID string, node uischema.Node, nodeID string, form map[string]string) sdk.PanelActionRequest {
	req := sdk.PanelActionRequest{Panel: panelID, Node: nodeID, Form: form}
	if node.Action != nil {
		req.Kind = node.Action.Kind
		req.Payload = node.Action.Payload
	}
	if node.Value != "" {
		req.Value = node.Value
	}
	if v, ok := form[nodeID]; ok {
		req.Value = v
	}
	return req
}
