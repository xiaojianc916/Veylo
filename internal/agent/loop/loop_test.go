package loop_test

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/exec"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/loop"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/session"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tool"
)

type scriptedProvider struct {
	calls int
	// scripts is consumed in order; the last one repeats.
	scripts []func() llm.Stream
	last    llm.Request
}

func (p *scriptedProvider) Family() llm.Family { return core.FamilyOpenAIChat }

func (p *scriptedProvider) Models(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "test"}}, nil
}

func (p *scriptedProvider) Stream(_ context.Context, req llm.Request) (llm.Stream, error) {
	p.last = req
	idx := p.calls
	if idx >= len(p.scripts) {
		idx = len(p.scripts) - 1
	}
	p.calls++
	return p.scripts[idx](), nil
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

func textStream(parts ...string) func() llm.Stream {
	return func() llm.Stream {
		var chunks []llm.Chunk
		for _, p := range parts {
			chunks = append(chunks, llm.Chunk{Kind: llm.StreamText, Text: p})
		}
		chunks = append(chunks, llm.Chunk{Kind: llm.StreamUsage, Usage: &core.TokenUsage{InputTokens: 10, OutputTokens: 2}})
		return &fakeStream{chunks: chunks}
	}
}

func toolStream(name, args string) func() llm.Stream {
	return func() llm.Stream {
		return &fakeStream{chunks: []llm.Chunk{
			{Kind: llm.StreamText, Text: "calling"},
			{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: name, Args: args}},
			{Kind: llm.StreamDone},
		}}
	}
}

func setupTurn(t *testing.T, provider llm.Provider, tools []tool.Tool, mode string) (*session.Actor, *mockRules) {
	t.Helper()
	return setupTurnWith(t, provider, tools, mode, nil)
}

func setupTurnWith(t *testing.T, provider llm.Provider, tools []tool.Tool, mode string, configure func(*loop.Deps)) (*session.Actor, *mockRules) {
	t.Helper()
	mem := store.NewMemory()
	reg := tool.NewRegistry()
	for _, tl := range tools {
		if err := reg.Add(tl); err != nil {
			t.Fatalf("add tool: %v", err)
		}
	}
	set := tool.Resolve(reg, nil, nil)

	var actor *session.Actor
	wiring := exec.Deps{Emit: func(ctx context.Context, events []core.SessionEvent) error {
		return actor.Append(ctx, events...)
	}}
	deps := loop.Deps{
		Provider: provider,
		Model:    llm.ModelInfo{ID: "test", ContextWindow: 100000, MaxOutput: 4096},
		ToolSet:  set,
		Exec:     exec.New(wiring),
		Rules:    &mockRules{},
		Bounds:   policy.Boundaries{WorkspaceRoot: t.TempDir()},
		System:   "you are a test agent",
	}
	if configure != nil {
		configure(&deps)
	}
	runner := loop.New(deps)
	a, err := session.NewActor(context.Background(), session.ActorDeps{Log: mem, Runner: runner}, core.NewSessionID())
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	actor = a
	t.Cleanup(a.Close)
	return actor, nil
}

type mockRules struct{ rules []policy.Rule }

func (m *mockRules) Rules(string, string) ([]policy.Rule, error) { return m.rules, nil }
func (m *mockRules) Add(_, _ string, r policy.Rule) error        { m.rules = append(m.rules, r); return nil }

func waitIdle(t *testing.T, a *session.Actor) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !a.Snapshot().Running {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("turn did not finish")
}

func TestPlainReply(t *testing.T) {
	p := &scriptedProvider{scripts: []func() llm.Stream{textStream("Hello", " there")}}
	a, _ := setupTurn(t, p, nil, "auto")
	if err := a.Submit(context.Background(), session.TurnInput{Text: "hi", Mode: "auto"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitIdle(t, a)
	snap := a.Snapshot()
	if len(snap.Messages) != 2 {
		t.Fatalf("messages = %+v", snap.Messages)
	}
	if got := snap.Messages[1].Parts[0].Text; got != "Hello there" {
		t.Fatalf("assistant = %q", got)
	}
	if snap.Usage.OutputTokens != 2 {
		t.Fatalf("usage = %+v", snap.Usage)
	}
}

func TestAssistantRecordsRequestTrace(t *testing.T) {
	p := &scriptedProvider{scripts: []func() llm.Stream{textStream("Hello")}}
	a, _ := setupTurn(t, p, nil, "auto")
	if err := a.Submit(context.Background(), session.TurnInput{Text: "hi", Mode: "auto"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitIdle(t, a)
	var trace *core.MessageTrace
	for _, event := range a.Recent(0) {
		if event.Type != core.TypeMessageAssistant {
			continue
		}
		data, err := core.DecodeEventPayload[core.MessageData](event)
		if err != nil {
			t.Fatalf("decode message: %v", err)
		}
		trace = data.Trace
	}
	if trace == nil {
		t.Fatal("assistant message has no request trace")
	}
	if trace.Usage.OutputTokens != 2 || !trace.UsageReported {
		t.Fatalf("trace usage = %+v reported %v", trace.Usage, trace.UsageReported)
	}
	if trace.StartedAt.IsZero() || trace.FirstTokenAt.IsZero() || trace.CompletedAt.IsZero() {
		t.Fatalf("trace timing = %+v", trace)
	}
	if trace.FirstTokenAt.Before(trace.StartedAt) || trace.CompletedAt.Before(trace.FirstTokenAt) {
		t.Fatalf("trace order = %v %v %v", trace.StartedAt, trace.FirstTokenAt, trace.CompletedAt)
	}
}

func TestEmptyReplyFailsTurn(t *testing.T) {
	p := &scriptedProvider{scripts: []func() llm.Stream{
		func() llm.Stream { return &fakeStream{} },
	}}
	a, _ := setupTurn(t, p, nil, "auto")
	if err := a.Submit(context.Background(), session.TurnInput{Text: "hi", Mode: "auto"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitIdle(t, a)
	snap := a.Snapshot()
	if snap.TurnStatus != "failed" || !strings.Contains(snap.TurnReason, "empty response") {
		t.Fatalf("turn outcome = %q / %q", snap.TurnStatus, snap.TurnReason)
	}
	if len(snap.Messages) != 2 {
		// The user turn and the one nudge reminder; no assistant reply.
		t.Fatalf("messages = %+v", snap.Messages)
	}
	for _, m := range snap.Messages {
		if m.Role == core.RoleAssistant {
			t.Fatalf("assistant message recorded for an empty turn: %+v", m)
		}
	}
}

func TestToolCallLoop(t *testing.T) {
	ran := false
	read := tool.Func{
		S: tool.Spec{ID: "builtin/fs/read", Title: "read", MaxEffects: tool.EffectRead,
			Schema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		PlanFn: func(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectRead}, nil
		},
		RunFn: func(context.Context, tool.Env, tool.Call, tool.Plan) (tool.Result, error) {
			ran = true
			return tool.TextResult("file contents"), nil
		},
	}
	p := &scriptedProvider{scripts: []func() llm.Stream{
		toolStream("read", `{"path":"a.txt"}`),
		textStream("done"),
	}}
	a, _ := setupTurn(t, p, []tool.Tool{read}, "auto")
	if err := a.Submit(context.Background(), session.TurnInput{Text: "read it", Mode: "auto"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitIdle(t, a)
	if !ran {
		t.Fatal("tool did not run")
	}
	if p.calls != 2 {
		t.Fatalf("provider calls = %d", p.calls)
	}
	var toolFinished bool
	snap := a.Snapshot()
	if len(snap.Messages) < 3 {
		t.Fatalf("messages = %+v", snap.Messages)
	}
	for _, m := range snap.Messages {
		for _, part := range m.Parts {
			if part.Kind == core.PartToolResult {
				toolFinished = true
			}
		}
	}
	if !toolFinished {
		t.Fatal("no tool result in the transcript")
	}
	if got := snap.Messages[len(snap.Messages)-1].Parts[0].Text; got != "done" {
		t.Fatalf("final = %q", got)
	}
}

func TestStepLimit(t *testing.T) {
	read := tool.Func{
		S: tool.Spec{ID: "builtin/fs/read", Title: "read", MaxEffects: tool.EffectRead},
		PlanFn: func(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectRead}, nil
		},
		RunFn: func(context.Context, tool.Env, tool.Call, tool.Plan) (tool.Result, error) {
			return tool.TextResult("again"), nil
		},
	}
	p := &scriptedProvider{scripts: []func() llm.Stream{toolStream("read", `{}`)}}
	mem := store.NewMemory()
	reg := tool.NewRegistry()
	_ = reg.Add(read)
	var actor *session.Actor
	runner := loop.New(loop.Deps{
		Provider: p, Model: llm.ModelInfo{ID: "test", ContextWindow: 100000},
		ToolSet: tool.Resolve(reg, nil, nil),
		Exec: exec.New(exec.Deps{Emit: func(ctx context.Context, e []core.SessionEvent) error {
			return actor.Append(ctx, e...)
		}}),
		MaxSteps: 3,
	})
	a, err := session.NewActor(context.Background(), session.ActorDeps{Log: mem, Runner: runner}, core.NewSessionID())
	if err != nil {
		t.Fatal(err)
	}
	actor = a
	defer a.Close()
	_ = a.Submit(context.Background(), session.TurnInput{Text: "go", Mode: "auto"})
	waitIdle(t, a)
	if p.calls != 3 {
		t.Fatalf("provider calls = %d", p.calls)
	}
}

func TestOpaqueIsStoredWithTheMessage(t *testing.T) {
	opaque := &core.Opaque{Family: core.FamilyAnthropic, Model: "test", Kind: "thinking",
		Data: json.RawMessage(`{"type":"thinking","thinking":"why","signature":"sig"}`)}
	p := &scriptedProvider{scripts: []func() llm.Stream{func() llm.Stream {
		return &fakeStream{chunks: []llm.Chunk{
			{Kind: llm.StreamReasoning, Text: "why"},
			{Kind: llm.StreamReasoning, Opaque: opaque},
			{Kind: llm.StreamText, Text: "answer"},
		}}
	}}}
	a, _ := setupTurn(t, p, nil, "auto")
	_ = a.Submit(context.Background(), session.TurnInput{Text: "go", Mode: "auto"})
	waitIdle(t, a)
	snap := a.Snapshot()
	found := false
	for _, part := range snap.Messages[1].Parts {
		if part.Opaque != nil && string(part.Opaque.Data) == string(opaque.Data) {
			found = true
		}
	}
	if !found {
		t.Fatalf("opaque part not stored: %+v", snap.Messages[1].Parts)
	}
}

type fakeSkills struct{}

func (fakeSkills) Listing(workspace string) string {
	if workspace == "w" {
		return "Available skills.\n- review: Review a change"
	}
	return ""
}

func TestSkillListingEntersThePrompt(t *testing.T) {
	p := &scriptedProvider{scripts: []func() llm.Stream{textStream("ok")}}
	actor, _ := setupTurnWith(t, p, nil, "ask", func(d *loop.Deps) {
		d.Skills = fakeSkills{}
	})
	if err := actor.Submit(context.Background(), session.TurnInput{Text: "hi", Workspace: "w"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitIdle(t, actor)
	if !strings.Contains(p.last.System, "review: Review a change") {
		t.Fatalf("skill listing missing from system prompt: %q", p.last.System)
	}
}

func TestLengthStopContinuesTheReply(t *testing.T) {
	provider := &scriptedProvider{scripts: []func() llm.Stream{
		func() llm.Stream {
			return &fakeStream{chunks: []llm.Chunk{
				{Kind: llm.StreamText, Text: "part one"},
				{Kind: llm.StreamDone, Reason: "length"},
			}}
		},
		func() llm.Stream {
			return &fakeStream{chunks: []llm.Chunk{
				{Kind: llm.StreamText, Text: " part two"},
				{Kind: llm.StreamDone, Reason: "stop"},
			}}
		},
	}}
	actor, _ := setupTurn(t, provider, nil, "auto")
	if err := actor.Submit(context.Background(), session.TurnInput{Text: "write a long answer", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, actor)
	if provider.calls != 2 {
		t.Fatalf("provider calls = %d, want 2", provider.calls)
	}
	var text strings.Builder
	for _, m := range actor.Snapshot().History {
		if m.Role == core.RoleAssistant {
			for _, p := range m.Parts {
				text.WriteString(p.Text)
			}
		}
	}
	if !strings.Contains(text.String(), "part one") || !strings.Contains(text.String(), "part two") {
		t.Fatalf("assistant text = %q", text.String())
	}
}

func TestEnvironmentAndDateReachThePrompt(t *testing.T) {
	provider := &scriptedProvider{scripts: []func() llm.Stream{textStream("ok")}}
	actor, _ := setupTurnWith(t, provider, nil, "auto", func(deps *loop.Deps) {
		deps.Environment = func() prompt.EnvInfo {
			return prompt.EnvInfo{
				Cwd: "/work", Platform: "linux", Shell: "bash", Model: "test",
				IsGit: true, Branch: "main", Status: "clean",
			}
		}
	})
	if err := actor.Submit(context.Background(), session.TurnInput{Text: "hi", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, actor)
	system := provider.last.System
	for _, want := range []string{"# Environment", "Primary working directory: /work", "# Context management"} {
		if !strings.Contains(system, want) {
			t.Fatalf("system missing %q:\n%s", want, system)
		}
	}
	// Git state is volatile and must stay out of the cached prefix.
	for _, volatile := range []string{"Current branch: main", "Status: (clean)"} {
		if strings.Contains(system, volatile) {
			t.Fatalf("system prefix contains volatile %q:\n%s", volatile, system)
		}
	}
	var dynamic strings.Builder
	for _, m := range provider.last.Messages {
		for _, p := range m.Parts {
			dynamic.WriteString(p.Text)
		}
	}
	for _, want := range []string{"Current branch: main", "Status: (clean)", "# Current date"} {
		if !strings.Contains(dynamic.String(), want) {
			t.Fatalf("dynamic missing %q: %q", want, dynamic.String())
		}
	}
}

func TestPlanModeReminderReachesTheModel(t *testing.T) {
	provider := &scriptedProvider{scripts: []func() llm.Stream{textStream("ok")}}
	actor, _ := setupTurn(t, provider, nil, "plan")
	if err := actor.Submit(context.Background(), session.TurnInput{Text: "plan this", Mode: "plan"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, actor)
	var all strings.Builder
	all.WriteString(provider.last.System)
	for _, m := range provider.last.Messages {
		for _, p := range m.Parts {
			all.WriteString(p.Text)
		}
	}
	if !strings.Contains(all.String(), "Plan mode is active") {
		t.Fatalf("plan reminder missing")
	}
}

func TestManualCompactWritesBoundary(t *testing.T) {
	provider := &scriptedProvider{scripts: []func() llm.Stream{textStream("ok")}}
	actor, _ := setupTurnWith(t, provider, nil, "auto", func(deps *loop.Deps) {
		deps.PruneKeepTokens = 1
		deps.KeepTokens = 1
		deps.Summarize = func(context.Context, prompt.CompactRequest) (string, core.TokenUsage, error) {
			return "<summary>intent: test\nnext: continue</summary>", core.TokenUsage{}, nil
		}
	})
	for i := 0; i < 3; i++ {
		if err := actor.Submit(context.Background(), session.TurnInput{Text: "hello", Mode: "auto"}); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, actor)
	}
	if err := actor.Compact(context.Background()); err != nil {
		t.Fatalf("compact: %v", err)
	}
	snap := actor.Snapshot()
	if snap.Summary == "" || snap.CompactedUpto == 0 {
		t.Fatalf("projection after compact = %+v", snap)
	}
	if len(snap.History) == 0 || !strings.Contains(snap.History[0].Parts[0].Text, "intent: test") {
		t.Fatalf("history does not start with the summary: %+v", snap.History)
	}
	// The boundary is the last summarized message, not the head: the newest
	// message must stay in the model's context.
	if len(snap.History) < 2 {
		t.Fatalf("compaction dropped the kept messages: %+v", snap.History)
	}
}

// TestStepSettlesLiveText checks the live tail is emptied once a step's message
// is durable: the tool that follows must not run while the live block still
// holds the text just committed, or the transcript shows that text twice.
func TestStepSettlesLiveText(t *testing.T) {
	liveAtTool := "<tool did not run>"
	var a *session.Actor
	read := tool.Func{
		S: tool.Spec{ID: "builtin/fs/read", Title: "read", MaxEffects: tool.EffectRead,
			Schema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		PlanFn: func(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectRead}, nil
		},
		RunFn: func(context.Context, tool.Env, tool.Call, tool.Plan) (tool.Result, error) {
			if live := a.Live(); live != nil {
				liveAtTool = live.Text
			}
			return tool.TextResult("file contents"), nil
		},
	}
	p := &scriptedProvider{scripts: []func() llm.Stream{
		toolStream("read", `{"path":"a.txt"}`),
		textStream("done"),
	}}
	a, _ = setupTurn(t, p, []tool.Tool{read}, "auto")
	if err := a.Submit(context.Background(), session.TurnInput{Text: "read it", Mode: "auto"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitIdle(t, a)
	if liveAtTool != "" {
		t.Fatalf("live text at the tool was %q, want empty", liveAtTool)
	}
}

func TestEmptyResponseIsNudgedOnce(t *testing.T) {
	p := &scriptedProvider{scripts: []func() llm.Stream{
		func() llm.Stream { return &fakeStream{chunks: []llm.Chunk{{Kind: llm.StreamDone, Reason: "stop"}}} },
		textStream("done"),
	}}
	a, _ := setupTurn(t, p, nil, "auto")
	if err := a.Submit(context.Background(), session.TurnInput{Text: "hi", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, a)
	if p.calls != 2 {
		t.Fatalf("provider calls = %d, want a nudge and a retry", p.calls)
	}
	if got := a.Snapshot().Messages[len(a.Snapshot().Messages)-1].Parts[0].Text; got != "done" {
		t.Fatalf("final = %q", got)
	}
}

func TestCutoffMidToolCallIsNotExecuted(t *testing.T) {
	ran := false
	read := tool.Func{
		S: tool.Spec{ID: "builtin/fs/read", Title: "read", MaxEffects: tool.EffectRead,
			Schema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		PlanFn: func(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectRead}, nil
		},
		RunFn: func(context.Context, tool.Env, tool.Call, tool.Plan) (tool.Result, error) {
			ran = true
			return tool.TextResult("contents"), nil
		},
	}
	p := &scriptedProvider{scripts: []func() llm.Stream{
		func() llm.Stream {
			return &fakeStream{chunks: []llm.Chunk{
				{Kind: llm.StreamText, Text: "calling"},
				{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "read", Args: `{"path":"a"}`}},
				{Kind: llm.StreamDone, Reason: "max_tokens"},
			}}
		},
		textStream("done"),
	}}
	a, _ := setupTurn(t, p, []tool.Tool{read}, "auto")
	if err := a.Submit(context.Background(), session.TurnInput{Text: "go", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, a)
	if ran {
		t.Fatal("a call cut off by the output limit was executed")
	}
	if p.calls != 2 {
		t.Fatalf("provider calls = %d", p.calls)
	}
	var failedResult bool
	for _, m := range a.Snapshot().Messages {
		for _, part := range m.Parts {
			if part.Kind == core.PartToolResult && part.Result != nil && part.Result.IsError {
				failedResult = true
			}
		}
	}
	if !failedResult {
		t.Fatal("the not-executed call has no result")
	}
}

func TestRepeatedFailureStopsTurn(t *testing.T) {
	read := tool.Func{
		S: tool.Spec{ID: "builtin/fs/read", Title: "read", MaxEffects: tool.EffectRead,
			Schema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		PlanFn: func(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectRead}, nil
		},
		RunFn: func(context.Context, tool.Env, tool.Call, tool.Plan) (tool.Result, error) {
			return tool.ErrorResult("boom"), nil
		},
	}
	p := &scriptedProvider{scripts: []func() llm.Stream{toolStream("read", `{"path":"a"}`)}}
	a, _ := setupTurn(t, p, []tool.Tool{read}, "auto")
	if err := a.Submit(context.Background(), session.TurnInput{Text: "go", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, a)
	if p.calls != 4 {
		t.Fatalf("provider calls = %d, want 4 before stopping", p.calls)
	}
	if got := a.Snapshot().TurnReason; got != "stuck" {
		t.Fatalf("turn reason = %q", got)
	}
}

func TestSubagentGetsAReportStep(t *testing.T) {
	read := tool.Func{
		S: tool.Spec{ID: "builtin/fs/read", Title: "read", MaxEffects: tool.EffectRead,
			Schema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		PlanFn: func(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectRead}, nil
		},
		RunFn: func(context.Context, tool.Env, tool.Call, tool.Plan) (tool.Result, error) {
			return tool.TextResult("contents"), nil
		},
	}
	p := &scriptedProvider{scripts: []func() llm.Stream{
		toolStream("read", `{"path":"a"}`),
		textStream("final report"),
	}}
	a, _ := setupTurnWith(t, p, []tool.Tool{read}, "auto", func(deps *loop.Deps) {
		deps.MaxSteps = 1
		deps.Subagent = true
	})
	if err := a.Submit(context.Background(), session.TurnInput{Text: "go", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, a)
	if p.calls != 2 {
		t.Fatalf("provider calls = %d, want the tool step and the report step", p.calls)
	}
	if len(p.last.Tools) != 0 {
		t.Fatalf("report step was offered %d tools", len(p.last.Tools))
	}
	if got := a.Snapshot().TurnReason; got != "step_limit" {
		t.Fatalf("turn reason = %q", got)
	}
}

func TestRefusalAndPauseAreHandled(t *testing.T) {
	refuse := &scriptedProvider{scripts: []func() llm.Stream{
		func() llm.Stream {
			return &fakeStream{chunks: []llm.Chunk{
				{Kind: llm.StreamText, Text: "I cannot"},
				{Kind: llm.StreamDone, Reason: "refusal"},
			}}
		},
		textStream("should not run"),
	}}
	a, _ := setupTurn(t, refuse, nil, "auto")
	if err := a.Submit(context.Background(), session.TurnInput{Text: "go", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, a)
	if refuse.calls != 1 {
		t.Fatalf("refusal called the model %d times", refuse.calls)
	}
	if got := a.Snapshot().TurnReason; got != "refusal" {
		t.Fatalf("refusal reason = %q", got)
	}

	pause := &scriptedProvider{scripts: []func() llm.Stream{
		func() llm.Stream {
			return &fakeStream{chunks: []llm.Chunk{{Kind: llm.StreamDone, Reason: "pause_turn"}}}
		},
		textStream("ok"),
	}}
	b, _ := setupTurn(t, pause, nil, "auto")
	if err := b.Submit(context.Background(), session.TurnInput{Text: "go", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, b)
	if pause.calls != 2 {
		t.Fatalf("pause_turn calls = %d", pause.calls)
	}
}
