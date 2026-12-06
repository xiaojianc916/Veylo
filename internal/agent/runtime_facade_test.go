package agent_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poietica/internal/agent"
	"poietica/internal/agent/core"
	"poietica/internal/agent/llm"
	"poietica/internal/agent/policy"
	"poietica/internal/agent/session"
	"poietica/internal/agent/store"
	"poietica/internal/agent/tool"
	"poietica/internal/agent/tools"
)

type fakeProvider struct {
	calls      int
	scripts    [][]llm.Chunk
	lastSystem string
	lastTools  []llm.ToolSchema
}

func (p *fakeProvider) Family() llm.Family { return core.FamilyOpenAIChat }

func (p *fakeProvider) Models(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "fake"}}, nil
}

func (p *fakeProvider) Stream(_ context.Context, req llm.Request) (llm.Stream, error) {
	p.lastSystem = req.System
	p.lastTools = req.Tools
	idx := p.calls
	if idx >= len(p.scripts) {
		idx = len(p.scripts) - 1
	}
	p.calls++
	return &fakeStream{chunks: p.scripts[idx]}, nil
}

type fakeStream struct {
	chunks []llm.Chunk
	pos    int
}

func (s *fakeStream) Recv() (llm.Chunk, error) {
	if s.pos >= len(s.chunks) {
		return llm.Chunk{}, io.EOF
	}
	chunk := s.chunks[s.pos]
	s.pos++
	return chunk, nil
}

func (s *fakeStream) Close() error { return nil }

func TestRuntimeRunsATurn(t *testing.T) {
	provider := &fakeProvider{scripts: [][]llm.Chunk{
		{
			{Kind: llm.StreamText, Text: "calling the tool"},
			{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "write", Args: `{"path":"out.txt","content":"hello"}`}},
		},
		{{Kind: llm.StreamText, Text: "done"}},
	}}
	registry := tool.NewRegistry()
	if err := tools.Register(registry); err != nil {
		t.Fatalf("register tools: %v", err)
	}
	mem := store.NewMemory()
	root := t.TempDir()
	rt := agent.NewRuntime(agent.Config{
		Provider: provider,
		Model:    llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048},
		System:   "test system",
		Bounds:   policy.Boundaries{WorkspaceRoot: root},
		MaxSteps: 10,
	}, agent.Deps{
		Log: mem, Drafts: mem.Drafts(), Blobs: mem.Blobs(), Tools: registry,
		Interact: core.HeadlessInteractor{},
	})
	sess, err := rt.Open(context.Background(), core.NewSessionID())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sess.Close()
	if err := sess.Submit(context.Background(), session.TurnInput{Text: "write a file", Mode: "auto"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && sess.Snapshot().Running {
		time.Sleep(2 * time.Millisecond)
	}
	snap := sess.Snapshot()
	if snap.Running {
		t.Fatal("turn did not finish")
	}
	if len(snap.Messages) < 3 {
		t.Fatalf("messages = %+v", snap.Messages)
	}
	last := snap.Messages[len(snap.Messages)-1]
	if last.Parts[0].Text != "done" {
		t.Fatalf("last message = %+v", last)
	}
	// The tool ran through the whole pipeline: policy allowed the write in
	// auto mode, and the result is paired with the call.
	foundResult := false
	for _, m := range snap.Messages {
		for _, part := range m.Parts {
			if part.Kind == core.PartToolResult {
				foundResult = true
			}
		}
	}
	if !foundResult {
		t.Fatal("no tool result in the transcript")
	}
	if provider.calls != 2 {
		t.Fatalf("provider calls = %d", provider.calls)
	}
}

// fakeStaticSource implements prompt.StaticSource.
type fakeStaticSource struct{ blocks []string }

func (f fakeStaticSource) Static(string) []string { return f.blocks }

// fakeSkillCatalog implements prompt.SkillSource.
type fakeSkillCatalog struct{}

func (fakeSkillCatalog) Listing(string) string {
	return "Available skills:\n- deploy: ship it\n"
}

// fakeSkillLoader implements tool.SkillLoader.
type fakeSkillLoader map[string]string

func (f fakeSkillLoader) LoadSkill(_, name string) (string, bool) {
	body, ok := f[name]
	return body, ok
}

// spawner records the child spec and returns an immediate report.
type spawner struct{ got tool.ChildSpec }

func (s *spawner) Spawn(_ context.Context, spec tool.ChildSpec) (tool.Child, error) {
	s.got = spec
	return childResult{}, nil
}

type childResult struct{}

func (childResult) Session() core.SessionID { return core.SessionID("child") }
func (childResult) Wait(context.Context) (tool.Result, error) {
	return tool.TextResult("child report"), nil
}

func TestRuntimePromptSourcesAndToolEnv(t *testing.T) {
	provider := &fakeProvider{scripts: [][]llm.Chunk{
		{
			{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "memory", Args: `{"action":"write","name":"note","content":"remember this"}`}},
			{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 1, Name: "skill", Args: `{"name":"deploy"}`}},
			{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 2, Name: "task", Args: `{"agent":"Explore","prompt":"look"}`}},
		},
		{{Kind: llm.StreamText, Text: "done"}},
	}}
	registry := tool.NewRegistry()
	if err := tools.Register(registry); err != nil {
		t.Fatalf("register tools: %v", err)
	}
	mem := store.NewMemory()
	root := t.TempDir()
	memoryDir := filepath.Join(root, "memory")
	spawner := &spawner{}
	rt := agent.NewRuntime(agent.Config{
		Provider: provider,
		Model:    llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048},
		System:   "test system",
		Static:   []string{"base static"},
		Source:   fakeStaticSource{blocks: []string{"project rule: keep it small"}},
		Skills:   fakeSkillCatalog{},
		Bounds:   policy.Boundaries{WorkspaceRoot: root},
		MaxSteps: 10,
	}, agent.Deps{
		Log: mem, Drafts: mem.Drafts(), Blobs: mem.Blobs(), Tools: registry,
		Interact:  core.HeadlessInteractor{},
		Skills:    fakeSkillLoader{"deploy": "deploy instructions"},
		MemoryDir: memoryDir,
		Spawner:   spawner,
	})
	id := core.NewSessionID()
	sess, err := rt.Open(context.Background(), id)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sess.Close()
	if err := sess.Submit(context.Background(), session.TurnInput{Text: "use the tools", Mode: "auto", Workspace: root}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && sess.Snapshot().Running {
		time.Sleep(2 * time.Millisecond)
	}
	if sess.Snapshot().Running {
		t.Fatal("turn did not finish")
	}
	data, err := os.ReadFile(filepath.Join(memoryDir, "note.md"))
	if err != nil || !strings.Contains(string(data), "remember this") {
		t.Fatalf("memory file = %q, %v", data, err)
	}
	for _, want := range []string{"base static", "project rule: keep it small", "deploy: ship it"} {
		if !strings.Contains(provider.lastSystem, want) {
			t.Errorf("system prompt missing %q:\n%s", want, provider.lastSystem)
		}
	}
	foundSkill := false
	for _, m := range sess.Snapshot().Messages {
		for _, part := range m.Parts {
			if part.Kind == core.PartToolResult && part.Result != nil {
				for _, rp := range part.Result.Content {
					if strings.Contains(rp.Text, "deploy instructions") {
						foundSkill = true
					}
				}
			}
		}
	}
	if !foundSkill {
		t.Fatal("skill body was not returned as a tool result")
	}
	if spawner.got.Parent != id {
		t.Fatalf("task parent = %q, want %q", spawner.got.Parent, id)
	}
}

// answeringInteractor answers every question with one option and approves
// every plan.
type answeringInteractor struct {
	asked []core.Interaction
}

func (i *answeringInteractor) Request(_ context.Context, in core.Interaction) (core.Response, error) {
	i.asked = append(i.asked, in)
	var data json.RawMessage
	switch in.Kind {
	case core.InteractionQuestion:
		data, _ = json.Marshal(core.QuestionResponse{Answer: "yes"})
	default:
		data, _ = json.Marshal(core.PlanReviewResponse{Approved: true})
	}
	return core.Response{Answered: true, Data: data}, nil
}

func TestAskUserPersistsInteractionEvents(t *testing.T) {
	provider := &fakeProvider{scripts: [][]llm.Chunk{
		{{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "ask_user", Args: `{"question":"Ship it?","options":["yes","no"]}`}}},
		{{Kind: llm.StreamText, Text: "done"}},
	}}
	registry := tool.NewRegistry()
	if err := tools.Register(registry); err != nil {
		t.Fatal(err)
	}
	interactor := &answeringInteractor{}
	mem := store.NewMemory()
	rt := agent.NewRuntime(agent.Config{
		Provider: provider,
		Model:    llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048},
		System:   "test",
		Bounds:   policy.Boundaries{WorkspaceRoot: t.TempDir()},
		MaxSteps: 10,
	}, agent.Deps{
		Log: mem, Drafts: mem.Drafts(), Blobs: mem.Blobs(), Tools: registry,
		Interact: interactor,
	})
	id := core.NewSessionID()
	sess, err := rt.Open(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Submit(context.Background(), session.TurnInput{Text: "ask", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && sess.Snapshot().Running {
		time.Sleep(2 * time.Millisecond)
	}
	if sess.Snapshot().Running {
		t.Fatal("turn did not finish")
	}
	if len(interactor.asked) != 1 || interactor.asked[0].Kind != core.InteractionQuestion {
		t.Fatalf("asked = %+v", interactor.asked)
	}
	events, err := mem.Read(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	requested, resolved := 0, 0
	for _, e := range events {
		switch e.Type {
		case core.TypeInteractionRequested:
			requested++
		case core.TypeInteractionResolved:
			resolved++
		}
	}
	if requested != 1 || resolved != 1 {
		t.Fatalf("requested=%d resolved=%d events=%v", requested, resolved, eventTypes(events))
	}
	last := sess.Snapshot().Messages[len(sess.Snapshot().Messages)-1]
	if !strings.Contains(last.Parts[0].Text, "yes") {
		found := false
		for _, m := range sess.Snapshot().Messages {
			for _, part := range m.Parts {
				if part.Kind == core.PartToolResult && part.Result != nil {
					for _, rp := range part.Result.Content {
						if strings.Contains(rp.Text, "yes") {
							found = true
						}
					}
				}
			}
		}
		if !found {
			t.Fatal("the answer never reached the model")
		}
	}
}

func eventTypes(events []core.SessionEvent) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, string(e.Type))
	}
	return out
}

func TestTodoProjectionPersistsAcrossReopen(t *testing.T) {
	provider := &fakeProvider{scripts: [][]llm.Chunk{
		{{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "todo", Args: `{"todos":[{"content":"a","status":"completed"},{"content":"b","status":"pending"}]}`}}},
		{{Kind: llm.StreamText, Text: "done"}},
	}}
	registry := tool.NewRegistry()
	if err := tools.Register(registry); err != nil {
		t.Fatal(err)
	}
	mem := store.NewMemory()
	rt := agent.NewRuntime(agent.Config{
		Provider: provider,
		Model:    llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048},
		System:   "test",
		Bounds:   policy.Boundaries{WorkspaceRoot: t.TempDir()},
		MaxSteps: 10,
	}, agent.Deps{Log: mem, Drafts: mem.Drafts(), Blobs: mem.Blobs(), Tools: registry, Interact: core.HeadlessInteractor{}})
	id := core.NewSessionID()
	sess, err := rt.Open(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Submit(context.Background(), session.TurnInput{Text: "plan", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && sess.Snapshot().Running {
		time.Sleep(2 * time.Millisecond)
	}
	if got := sess.Snapshot().Todos; len(got) != 2 || got[1].Content != "b" {
		t.Fatalf("todos = %+v", got)
	}
	// A fresh actor replays the log and rebuilds the same projection.
	reopened, err := rt.Open(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got := reopened.Snapshot().Todos; len(got) != 2 || got[0].Status != core.TodoCompleted {
		t.Fatalf("replayed todos = %+v", got)
	}
	sess.Close()
}

func TestRuntimeDropsToolsTheDialectCannotExpress(t *testing.T) {
	provider := &fakeProvider{scripts: [][]llm.Chunk{{{Kind: llm.StreamText, Text: "ok"}}}}
	registry := tool.NewRegistry()
	add := func(id, schema string) {
		t.Helper()
		if err := registry.Add(tool.Func{
			S: tool.Spec{ID: tool.ID(id), Title: id, Description: id, Schema: json.RawMessage(schema), MaxEffects: tool.EffectRead},
			RunFn: func(context.Context, tool.Env, tool.Call, tool.Plan) (tool.Result, error) {
				return tool.TextResult("x"), nil
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("builtin/test/ok", `{"type":"object","properties":{"path":{"type":"string"}}}`)
	add("builtin/test/bad", `{"type":"object","anyOf":[{"required":["a"]}]}`)
	var notices []string
	rt := agent.NewRuntime(agent.Config{
		Provider: provider,
		Model:    llm.ModelInfo{ID: "strict", ContextWindow: 100000, MaxOutput: 2048, Caps: llm.Caps{SchemaDialect: llm.DialectConservative}},
		System:   "test",
		Bounds:   policy.Boundaries{WorkspaceRoot: t.TempDir()},
		MaxSteps: 5,
	}, agent.Deps{
		Log: store.NewMemory(), Tools: registry, Interact: core.HeadlessInteractor{},
		Diagnostic: func(msg string) { notices = append(notices, msg) },
	})
	sess, err := rt.Open(context.Background(), core.NewSessionID())
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Submit(context.Background(), session.TurnInput{Text: "hi", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && sess.Snapshot().Running {
		time.Sleep(2 * time.Millisecond)
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "builtin/test/bad") {
		t.Fatalf("notices = %v", notices)
	}
	if len(provider.lastTools) != 1 || provider.lastTools[0].Name != "ok" {
		t.Fatalf("tools = %+v", provider.lastTools)
	}
}
