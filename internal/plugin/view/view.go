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

const SlowRender = 300 * time.Millisecond

const ChangeDebounce = 150 * time.Millisecond

const MaxFailures = 3

const PanelDeadline = 5 * time.Second

type PanelSource interface {
	RenderPanel(ctx context.Context, pluginID, panel string, form map[string]string) (sdk.PanelResult, error)
	PanelAction(ctx context.Context, pluginID string, req sdk.PanelActionRequest) (sdk.PanelResult, error)
}

type Options struct {
	Host      PanelSource
	Post      func(fn func())
	Run       func(fn func())
	Now       func() time.Time
	OnChanged func()
}

// Typing never calls the plugin, only an action does. The signals are what the
// widgets edit on the UI thread; the values map is the snapshot a plugin call
// reads from another goroutine.
type Form struct {
	mu       sync.Mutex
	text     map[string]*ui.Signal[string]
	checks   map[string]*ui.Signal[bool]
	snapshot map[string]string
}

func NewForm() *Form {
	return &Form{
		text:     map[string]*ui.Signal[string]{},
		checks:   map[string]*ui.Signal[bool]{},
		snapshot: map[string]string{},
	}
}

func newForm() *Form { return NewForm() }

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

func (f *Form) SetText(n uischema.Node, value string) {
	f.Text(n).Set(value)
	f.mu.Lock()
	f.snapshot[n.ID] = value
	f.mu.Unlock()
}

func (f *Form) SetChecked(n uischema.Node, checked bool) {
	f.Checked(n).Set(checked)
	f.mu.Lock()
	f.snapshot[n.ID] = checkedValue(checked)
	f.mu.Unlock()
}

func (f *Form) syncText(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sig, ok := f.text[id]; ok {
		f.snapshot[id] = sig.Peek()
	}
}

func (f *Form) syncCheck(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sig, ok := f.checks[id]; ok {
		f.snapshot[id] = checkedValue(sig.Peek())
	}
}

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

	loaded            bool
	loading           bool
	since             time.Time
	err               string
	notice            string
	failures          int
	paused            bool
	lastInvalidate    time.Time
	pendingInvalidate bool
	changeTimers      map[string]*time.Timer
	pendingChange     *uischema.Node
	generation        int
}

type Snapshot struct {
	Title   string
	Root    uischema.Node
	Loading bool
	Slow    bool
	Err     string
	Notice  string
	Paused  bool
}

type Model struct {
	host     PanelSource
	post     func(func())
	run      func(fn func())
	now      func() time.Time
	onChange func()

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

func (m *Model) revise() {
	m.post(m.bumpRevision)
}

func (m *Model) bumpRevision() {
	m.revision.Update(func(n int) int { return n + 1 })
}

func Key(pluginID, panelID string) string { return pluginID + "/" + panelID }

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
