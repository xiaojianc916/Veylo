package view_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"veylo/internal/plugin/view"
	sdk "veylo/sdk/api"
	"veylo/sdk/uischema"
)

// fakePanels answers panel calls and records requests.
type fakePanels struct {
	mu       sync.Mutex
	renders  int
	actions  []sdk.PanelActionRequest
	fail     int
	renderFn func(req sdk.PanelRenderRequest) (sdk.PanelResult, error)
}

func (f *fakePanels) RenderPanel(_ context.Context, _ string, panel string, form map[string]string) (sdk.PanelResult, error) {
	f.mu.Lock()
	f.renders++
	remaining := f.fail
	f.fail--
	fn := f.renderFn
	f.mu.Unlock()
	if remaining > 0 {
		return sdk.PanelResult{}, errors.New("plugin is down")
	}
	if fn != nil {
		return fn(sdk.PanelRenderRequest{Panel: panel, Form: form})
	}
	return sdk.PanelResult{Title: "Fake", Root: uischema.Node{
		Type: uischema.Stack,
		Children: []uischema.Node{
			{Type: uischema.Text, Text: "ready"},
			{Type: uischema.Button, ID: "go", Text: "Go", Action: &uischema.Action{Kind: "click"}},
		},
	}}, nil
}

func (f *fakePanels) PanelAction(_ context.Context, _ string, req sdk.PanelActionRequest) (sdk.PanelResult, error) {
	f.mu.Lock()
	f.actions = append(f.actions, req)
	f.mu.Unlock()
	return sdk.PanelResult{Root: uischema.Node{Type: uischema.Text, Text: "clicked " + req.Node}}, nil
}

// inline runs jobs immediately so a test sees the result without waiting.
func inline(fn func()) { fn() }

func newModel(source view.PanelSource) *view.Model {
	return view.New(view.Options{Host: source, Run: inline})
}

func TestOpenRendersAndSnapshotIsReadable(t *testing.T) {
	fake := &fakePanels{}
	m := newModel(fake)
	m.Open("fixture.demo", "fixture.panel")
	key := view.Key("fixture.demo", "fixture.panel")
	snap := m.Snapshot(key)
	if snap.Title != "Fake" || snap.Loading || snap.Err != "" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if len(snap.Root.Children) != 2 || snap.Root.Children[0].Text != "ready" {
		t.Fatalf("root = %+v", snap.Root)
	}
}

func TestActionSendsFormAndReplacesTree(t *testing.T) {
	fake := &fakePanels{}
	m := newModel(fake)
	key := view.Key("fixture.demo", "fixture.panel")
	m.Open("fixture.demo", "fixture.panel")
	panel, _ := m.Panel(key)
	*panel.Form.Text(uischema.Node{Type: uischema.Input, ID: "name"}) = "typed"
	m.SetForm(key, "extra", "value")
	m.Action(key, "go", uischema.Node{ID: "go", Action: &uischema.Action{Kind: "click"}})
	if len(fake.actions) != 1 {
		t.Fatalf("actions = %+v", fake.actions)
	}
	req := fake.actions[0]
	if req.Node != "go" || req.Kind != "click" || req.Form["name"] != "typed" || req.Form["extra"] != "value" {
		t.Fatalf("request = %+v", req)
	}
	if text := m.Snapshot(key).Root.Text; text != "clicked go" {
		t.Fatalf("tree = %q", text)
	}
}

func TestFailuresPauseThePanel(t *testing.T) {
	fake := &fakePanels{fail: view.MaxFailures}
	m := newModel(fake)
	key := view.Key("fixture.demo", "fixture.panel")
	m.Open("fixture.demo", "fixture.panel")
	for i := 0; i < view.MaxFailures; i++ {
		m.Reload(key)
	}
	snap := m.Snapshot(key)
	if !snap.Paused || !strings.Contains(snap.Err, "plugin is down") {
		t.Fatalf("snapshot = %+v", snap)
	}
	before := fake.renders
	m.Reload(key)
	if fake.renders != before {
		t.Fatal("a paused panel must not render again")
	}
	m.Retry(key)
	if snap := m.Snapshot(key); snap.Paused || snap.Err != "" {
		t.Fatalf("after retry = %+v", snap)
	}
}

func TestStaleResultIsDropped(t *testing.T) {
	var calls int
	fake := &fakePanels{}
	fake.renderFn = func(sdk.PanelRenderRequest) (sdk.PanelResult, error) {
		calls++
		text := "newest"
		if calls > 1 {
			text = "stale"
		}
		return sdk.PanelResult{Root: uischema.Node{Type: uischema.Text, Text: text}}, nil
	}
	var queued []func()
	m := view.New(view.Options{Host: fake, Run: func(fn func()) { queued = append(queued, fn) }})
	key := view.Key("fixture.demo", "fixture.panel")
	m.Open("fixture.demo", "fixture.panel")
	m.Reload(key)
	if len(queued) != 2 {
		t.Fatalf("queued = %d", len(queued))
	}
	// The newest request wins; the older result arrives later and is dropped.
	queued[1]()
	if text := m.Snapshot(key).Root.Text; text != "newest" {
		t.Fatalf("newest result = %q", text)
	}
	queued[0]()
	if text := m.Snapshot(key).Root.Text; text != "newest" {
		t.Fatalf("stale result overwrote the tree: %q", text)
	}
}
