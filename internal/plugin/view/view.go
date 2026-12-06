// Package view turns plugin contributions into widgets.
//
// It is the one package that knows both the plugin host and the design system
// (plan §6.2). Two jobs:
//
//   - A declarative UI tree (sdk/uischema) is drawn with tokens and components.
//   - Panels are snapshots. The UI thread only reads a panel's current tree;
//     a render or an action runs on the plugin's worker and posts the result
//     back through the dispatcher, so plugin code never runs in a frame
//     (plan §4.9).
//
// Slot contributions stay data: the shell maps host.Panels() onto its own dock
// the same way it maps a built-in panel, so a plugin panel is not a special
// case in the dock.
package view

import (
	"context"
	"strings"
	"sync"
	"time"

	sdk "veylo/sdk/api"
	"veylo/sdk/uischema"
)

// SlowRender is when a panel starts showing its progress bar. The old tree
// stays readable underneath while the plugin works.
const SlowRender = 300 * time.Millisecond

// MaxFailures pauses a panel after that many consecutive failures, so a broken
// plugin stops re-rendering on every frame.
const MaxFailures = 3

// PanelSource renders plugin panels. host.Host implements it; tests fake it so
// the snapshot rules can be checked without a wasm runtime.
type PanelSource interface {
	RenderPanel(ctx context.Context, pluginID, panel string, form map[string]string) (sdk.PanelResult, error)
	PanelAction(ctx context.Context, pluginID string, req sdk.PanelActionRequest) (sdk.PanelResult, error)
}

// Options configure a Model.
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
type Form struct {
	mu     sync.Mutex
	text   map[string]*string
	checks map[string]*bool
}

// NewForm returns an empty form. Panels create one; tests and callers that
// render a tree without a panel use it too.
func NewForm() *Form {
	return &Form{text: map[string]*string{}, checks: map[string]*bool{}}
}

// newForm returns an empty form.
func newForm() *Form { return NewForm() }

// Text returns the value of a text node, creating it from the node's default.
func (f *Form) Text(n uischema.Node) *string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.text[n.ID]; ok {
		return v
	}
	value := n.Value
	f.text[n.ID] = &value
	return &value
}

// Checked returns the value of a checkbox, creating it from the node's default.
func (f *Form) Checked(n uischema.Node) *bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.checks[n.ID]; ok {
		return v
	}
	value := n.Checked
	f.checks[n.ID] = &value
	return &value
}

// values flattens the form for an action request.
func (f *Form) values() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for id, v := range f.text {
		out[id] = *v
	}
	for id, v := range f.checks {
		if *v {
			out[id] = "true"
		} else {
			out[id] = "false"
		}
	}
	return out
}

// Panel is one open panel's state.
type Panel struct {
	PluginID string
	ID       string
	Title    string
	Root     uischema.Node
	Form     *Form

	loaded   bool
	loading  bool
	since    time.Time
	err      string
	failures int
	paused   bool
	// generation drops a result that arrived after a newer request.
	generation int
}

// Snapshot is the immutable part of a panel a frame reads.
type Snapshot struct {
	Title   string
	Root    uischema.Node
	Loading bool
	// Slow is true once loading has passed the progress threshold.
	Slow bool
	Err  string
	// Paused is set after repeated failures; the panel shows a retry control.
	Paused bool
}

// Model holds every open panel.
type Model struct {
	host     PanelSource
	post     func(func())
	run      func(fn func())
	now      func() time.Time
	onChange func()

	mu     sync.Mutex
	panels map[string]*Panel
}

// New returns a model.
func New(o Options) *Model {
	m := &Model{
		host: o.Host, post: o.Post, run: o.Run, now: o.Now, onChange: o.OnChanged,
		panels: map[string]*Panel{},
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

// changed reports that a frame should redraw.
func (m *Model) changed() {
	if m.onChange != nil {
		m.onChange()
	}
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

// Panel returns a panel's state, for events and tests.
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
		Title: p.Title, Root: p.Root, Err: p.err, Paused: p.paused,
	}
	if p.loading {
		s.Loading = true
		s.Slow = m.now().Sub(p.since) >= SlowRender
	}
	return s
}

// Reload renders a panel from its manifest ID.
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

	m.run(func() {
		res, err := m.host.RenderPanel(context.Background(), pluginID, panelID, m.formValues(key))
		m.post(func() { m.finish(key, gen, res, err) })
	})
}

// Action forwards a click from a rendered node.
func (m *Model) Action(key, nodeID string, node uischema.Node) {
	m.mu.Lock()
	p, ok := m.panels[key]
	if !ok || p.paused {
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

	m.run(func() {
		res, err := m.host.PanelAction(context.Background(), pluginID, req)
		m.post(func() { m.finish(key, gen, res, err) })
	})
}

// Retry clears a paused panel and renders it again.
func (m *Model) Retry(key string) {
	m.mu.Lock()
	if p, ok := m.panels[key]; ok {
		p.paused = false
		p.failures = 0
	}
	m.mu.Unlock()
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
	if inFlight {
		// The in-flight result is newer than what the plugin just changed, and
		// the next frame will draw it; the plugin's own update follows.
		return
	}
	m.Reload(key)
}

// SetForm records a typed value without calling the plugin.
func (m *Model) SetForm(key, nodeID, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.panels[key]
	if !ok {
		return
	}
	v := value
	p.Form.mu.Lock()
	p.Form.text[nodeID] = &v
	p.Form.mu.Unlock()
}

// finish applies a plugin result to the snapshot.
func (m *Model) finish(key string, gen int, res sdk.PanelResult, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.panels[key]
	if !ok || p.generation != gen {
		return
	}
	p.loading = false
	if err != nil {
		p.err = err.Error()
		p.failures++
		if p.failures >= MaxFailures {
			p.paused = true
		}
		return
	}
	if strings.TrimSpace(res.Title) != "" {
		p.Title = res.Title
	}
	root, problems := uischema.Validate(res.Root)
	if len(problems) > 0 {
		p.err = problems[0]
	}
	p.Root = root
	p.loaded = true
	p.failures = 0
	p.err = ""
}

// formValues snapshots a panel's form.
func (m *Model) formValues(key string) map[string]string {
	m.mu.Lock()
	p, ok := m.panels[key]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return p.Form.values()
}

// panelID returns a panel's manifest ID.
func panelID(p *Panel) string { return p.ID }

// actionRequest builds the ABI request for a clicked node.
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
