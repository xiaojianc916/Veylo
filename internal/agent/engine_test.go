package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/providers"
	"poietica/internal/agent/session"
	"poietica/internal/domain"
	"poietica/internal/store"
	"poietica/internal/tools"
)

type fakeClient struct {
	mu      sync.Mutex
	respond func(req providers.Request, call int) []providers.Event
	calls   int
	reqs    []providers.Request
}

func (f *fakeClient) Stream(ctx context.Context, req providers.Request) (<-chan providers.Event, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	events := f.respond(req, n)
	ch := make(chan providers.Event, 64)
	go func() {
		defer close(ch)
		for _, ev := range events {
			select {
			case ch <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}

func (f *fakeClient) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeClient) requests() []providers.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]providers.Request(nil), f.reqs...)
}

func newTestEngine(t *testing.T, fake *fakeClient) (*Engine, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.EnsureDefaultProfile(); err != nil {
		t.Fatal(err)
	}
	reg := tools.BuiltinRegistry()
	e := New(st, reg)
	e.SetClientFactory(func(p domain.Profile) (providers.Client, error) { return fake, nil })
	e.SetArtifactsDir(filepath.Join(t.TempDir(), "artifacts"))
	return e, st
}

func newThread(t *testing.T, st *store.Store, mode domain.ApprovalMode) domain.Thread {
	t.Helper()
	th, err := st.CreateThread(domain.Thread{
		Title:        "Test",
		Workspace:    t.TempDir(),
		ApprovalMode: mode,
	})
	if err != nil {
		t.Fatal(err)
	}
	return th
}

func waitFor(t *testing.T, timeout time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func waitIdle(t *testing.T, e *Engine, id string) {
	t.Helper()
	waitFor(t, 8*time.Second, func() bool { return !e.Active(id) })
}

func lastRole(req providers.Request) string {
	if len(req.Messages) == 0 {
		return ""
	}
	return req.Messages[len(req.Messages)-1].Role
}

func toolThenDone(name, args, final string) func(providers.Request, int) []providers.Event {
	return func(req providers.Request, call int) []providers.Event {
		if lastRole(req) == "tool" {
			return []providers.Event{
				{Type: providers.EventText, Text: final},
				{Type: providers.EventDone},
			}
		}
		return []providers.Event{
			{Type: providers.EventToolCallStart, Index: 0, ID: "call_1", Name: name},
			{Type: providers.EventToolCallDelta, Index: 0, ArgumentsDelta: args},
			{Type: providers.EventToolCallEnd, Index: 0, ID: "call_1", Name: name, ArgumentsDelta: args},
			{Type: providers.EventDone},
		}
	}
}

func TestApprovalApproveRunsTool(t *testing.T) {
	args := `{"path":"out.txt","content":"hello"}`
	fake := &fakeClient{respond: toolThenDone("write_file", args, "Created out.txt.")}
	e, st := newTestEngine(t, fake)
	th := newThread(t, st, domain.ApprovalBuild)

	if _, _, err := e.Send(th.ID, "write the file"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool {
		s, ok := e.Snapshot(th.ID)
		return ok && s.Pending != nil
	})
	s, _ := e.Snapshot(th.ID)
	if s.Pending.ToolName != "write_file" {
		t.Fatalf("pending = %+v", s.Pending)
	}
	if err := e.ResolveApproval(s.Pending.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e, th.ID)

	data, err := os.ReadFile(filepath.Join(th.Workspace, "out.txt"))
	if err != nil || string(data) != "hello" {
		t.Fatalf("file = %q, %v", data, err)
	}
	msgs, _ := st.ListMessages(th.ID)
	var sawToolDone, sawFinal bool
	for _, m := range msgs {
		for _, tc := range m.ToolCalls() {
			if tc.Name == "write_file" && tc.Status == domain.ToolDone {
				sawToolDone = true
			}
		}
		if m.Role == domain.RoleAssistant && strings.Contains(m.Text(), "Created out.txt.") {
			sawFinal = true
		}
	}
	if !sawToolDone || !sawFinal {
		t.Fatalf("messages = %+v", msgs)
	}
	ap, err := st.GetApproval(s.Pending.ID)
	if err != nil || ap.Status != domain.ApprovalApproved {
		t.Fatalf("approval = %+v, %v", ap, err)
	}
}

func TestApprovalDenyBlocksTool(t *testing.T) {
	args := `{"path":"no.txt","content":"x"}`
	fake := &fakeClient{respond: toolThenDone("write_file", args, "Not written.")}
	e, st := newTestEngine(t, fake)
	th := newThread(t, st, domain.ApprovalBuild)
	if _, _, err := e.Send(th.ID, "write"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool {
		s, ok := e.Snapshot(th.ID)
		return ok && s.Pending != nil
	})
	s, _ := e.Snapshot(th.ID)
	if err := e.ResolveApproval(s.Pending.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e, th.ID)
	if _, err := os.Stat(filepath.Join(th.Workspace, "no.txt")); !os.IsNotExist(err) {
		t.Fatalf("file should not exist: %v", err)
	}
	msgs, _ := st.ListMessages(th.ID)
	var denied bool
	for _, m := range msgs {
		for _, tc := range m.ToolCalls() {
			if tc.Name == "write_file" && tc.Status == domain.ToolDenied {
				denied = true
			}
		}
	}
	if !denied {
		t.Fatalf("tool was not denied: %+v", msgs)
	}
}

func TestPlanModeDeniesWriteWithoutApproval(t *testing.T) {
	args := `{"path":"plan.txt","content":"x"}`
	fake := &fakeClient{respond: toolThenDone("write_file", args, "I cannot write in plan mode.")}
	e, st := newTestEngine(t, fake)
	th := newThread(t, st, domain.ApprovalPlan)
	if _, _, err := e.Send(th.ID, "write"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e, th.ID)
	if _, ok := e.Snapshot(th.ID); ok {
		t.Fatal("run should be finished")
	}
	if _, err := os.Stat(filepath.Join(th.Workspace, "plan.txt")); !os.IsNotExist(err) {
		t.Fatalf("plan mode wrote a file: %v", err)
	}
	msgs, _ := st.ListMessages(th.ID)
	var denied bool
	for _, m := range msgs {
		for _, tc := range m.ToolCalls() {
			if tc.Name == "write_file" && tc.Status == domain.ToolDenied {
				denied = true
			}
		}
	}
	if !denied {
		t.Fatalf("tool was not denied: %+v", msgs)
	}
}

func TestReadOnlyToolRunsWithoutApproval(t *testing.T) {
	if err := os.WriteFile(filepath.Join(t.TempDir(), "x"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	args := `{"path":"."}`
	fake := &fakeClient{respond: toolThenDone("list_directory", args, "Listed.")}
	e, st := newTestEngine(t, fake)
	th, _ := st.CreateThread(domain.Thread{Title: "Read", Workspace: dir, ApprovalMode: domain.ApprovalBuild})
	if _, _, err := e.Send(th.ID, "list files"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e, th.ID)
	msgs, _ := st.ListMessages(th.ID)
	var done bool
	for _, m := range msgs {
		for _, tc := range m.ToolCalls() {
			if tc.Name == "list_directory" && tc.Status == domain.ToolDone && strings.Contains(tc.Result, "a.txt") {
				done = true
			}
		}
	}
	if !done {
		t.Fatalf("read-only tool did not run: %+v", msgs)
	}
}

func TestSteerIsIncludedInNextRound(t *testing.T) {
	gate := make(chan struct{})
	var once sync.Once
	fake := &fakeClient{}
	fake.respond = func(req providers.Request, call int) []providers.Event {
		if call == 1 {
			return []providers.Event{
				{Type: providers.EventText, Text: "working"},
				{Type: providers.EventDone},
			}
		}
		return []providers.Event{{Type: providers.EventText, Text: "done"}, {Type: providers.EventDone}}
	}
	// Hold the first stream open so the steer arrives while it is active.
	fake.respond = wrapGate(fake.respond, gate, &once)
	e, st := newTestEngine(t, fake)
	th := newThread(t, st, domain.ApprovalBuild)
	if _, _, err := e.Send(th.ID, "first"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool { return e.Active(th.ID) })
	waitFor(t, 5*time.Second, func() bool { return fake.callCount() >= 1 })
	if _, _, err := e.SendWithIntent(th.ID, "also this", IntentSteer); err != nil {
		t.Fatal(err)
	}
	close(gate)
	waitIdle(t, e, th.ID)
	reqs := fake.requests()
	if len(reqs) < 2 {
		t.Fatalf("requests = %d", len(reqs))
	}
	var found bool
	for _, m := range reqs[len(reqs)-1].Messages {
		if m.Role == "user" && strings.Contains(m.Content, "also this") {
			found = true
		}
	}
	if !found {
		t.Fatalf("steer missing from last request: %+v", reqs[len(reqs)-1].Messages)
	}
}

func wrapGate(fn func(providers.Request, int) []providers.Event, gate chan struct{}, once *sync.Once) func(providers.Request, int) []providers.Event {
	return func(req providers.Request, call int) []providers.Event {
		if call == 1 {
			once.Do(func() { <-gate })
		}
		return fn(req, call)
	}
}

func TestFollowUpQueuesAndRuns(t *testing.T) {
	gate := make(chan struct{})
	var once sync.Once
	fake := &fakeClient{respond: func(req providers.Request, call int) []providers.Event {
		return []providers.Event{{Type: providers.EventText, Text: "ok"}, {Type: providers.EventDone}}
	}}
	fake.respond = wrapGate(fake.respond, gate, &once)
	e, st := newTestEngine(t, fake)
	th := newThread(t, st, domain.ApprovalBuild)
	if _, _, err := e.Send(th.ID, "first"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool { return e.Active(th.ID) })
	if _, started, err := e.Send(th.ID, "second"); err != nil || started {
		t.Fatalf("queued send started=%v err=%v", started, err)
	}
	if q := e.Queued(th.ID); len(q) != 1 {
		t.Fatalf("queue = %d", len(q))
	}
	close(gate)
	waitIdle(t, e, th.ID)
	waitFor(t, 5*time.Second, func() bool {
		msgs, _ := st.ListMessages(th.ID)
		var users int
		for _, m := range msgs {
			if m.Role == domain.RoleUser {
				users++
			}
		}
		return users == 2
	})
	runs, _ := st.ListRuns(th.ID, 10)
	if len(runs) < 2 {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestSubagentTool(t *testing.T) {
	var mu sync.Mutex
	round := 0
	fake := &fakeClient{respond: func(req providers.Request, call int) []providers.Event {
		mu.Lock()
		round++
		mu.Unlock()
		if strings.Contains(req.System, "research subagent") {
			if round == 1 {
				args := `{"path":"a.txt"}`
				return []providers.Event{
					{Type: providers.EventToolCallStart, Index: 0, ID: "sub_1", Name: "read_file"},
					{Type: providers.EventToolCallEnd, Index: 0, ID: "sub_1", Name: "read_file", ArgumentsDelta: args},
					{Type: providers.EventDone},
				}
			}
			return []providers.Event{{Type: providers.EventText, Text: "Found the answer."}, {Type: providers.EventDone}}
		}
		return []providers.Event{{Type: providers.EventText, Text: "main"}, {Type: providers.EventDone}}
	}}
	e, st := newTestEngine(t, fake)
	th := newThread(t, st, domain.ApprovalBuild)
	if err := os.WriteFile(filepath.Join(th.Workspace, "a.txt"), []byte("answer"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool, ok := e.tools.Get("agent_task")
	if !ok {
		t.Fatal("agent_task not registered")
	}
	out, err := tool.Run(context.Background(), json.RawMessage(`{"prompt":"find the answer"}`), tools.Env{
		Workspace: th.Workspace, ThreadID: th.ID, ProfileID: th.ProfileID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Found the answer.") {
		t.Fatalf("subagent output = %q", out)
	}
}

func TestEngineRecordsSessionEvents(t *testing.T) {
	fake := &fakeClient{respond: func(providers.Request, int) []providers.Event {
		return []providers.Event{{Type: providers.EventText, Text: "hello"}, {Type: providers.EventDone}}
	}}
	e, st := newTestEngine(t, fake)
	th := newThread(t, st, domain.ApprovalBuild)
	if _, _, err := e.Send(th.ID, "hi"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e, th.ID)
	events, err := session.NewSQLiteEventStore(st.DB()).List(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[core.EventType]bool{
		core.EventSessionCreated: false,
		core.EventTurnStarted:    false,
		core.EventModelSelected:  false,
		core.EventModelRequest:   false,
		core.EventModelComplete:  false,
		core.EventTurnComplete:   false,
	}
	for _, ev := range events {
		if _, ok := want[ev.Type]; ok {
			want[ev.Type] = true
		}
	}
	for typ, seen := range want {
		if !seen {
			t.Fatalf("event %s missing from %d events: %+v", typ, len(events), events)
		}
	}
}
