package agentbench

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"veylo/internal/agent"
	"veylo/internal/agent/change"
	"veylo/internal/agent/core"
	"veylo/internal/agent/exec"
	"veylo/internal/agent/hook"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/session"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tasks"
	"veylo/internal/agent/tool"
	"veylo/internal/agent/tools"
)

// ------------------------------------------------------------------ chunks

func textChunk(s string) llm.Chunk { return llm.Chunk{Kind: llm.StreamText, Text: s} }

func reasoningChunk(s string) llm.Chunk { return llm.Chunk{Kind: llm.StreamReasoning, Text: s} }

func callChunk(name, args string) llm.Chunk {
	return llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: name, Args: args}}
}

func callDelta(index int, name, args string) llm.CallDelta {
	return llm.CallDelta{Index: index, Name: name, Args: args}
}

func usageChunk(input, output int) llm.Chunk {
	return llm.Chunk{Kind: llm.StreamUsage, Usage: &core.TokenUsage{InputTokens: input, OutputTokens: output}}
}

func doneChunk(reason string) llm.Chunk { return llm.Chunk{Kind: llm.StreamDone, Reason: reason} }

// say is a complete text answer.
func say(answer string) []llm.Chunk {
	return []llm.Chunk{textChunk(answer), doneChunk("stop")}
}

// toolStep is one model step that calls tools and stops.
func toolStep(calls ...llm.Chunk) []llm.Chunk {
	out := append([]llm.Chunk(nil), calls...)
	return append(out, doneChunk("tool_use"))
}

// benchModel is the model the scripted provider answers as.
func benchModel() llm.ModelInfo {
	return llm.ModelInfo{
		ID:            "bench-model",
		Family:        core.FamilyOpenAIChat,
		DisplayName:   "bench",
		ContextWindow: 200_000,
		MaxOutput:     4096,
		Caps:          llm.Caps{Tools: true, ParallelTools: true},
	}
}

// ------------------------------------------------------------ fake provider

// scriptProvider replays a chunk script per Stream call, like a deterministic
// model. It records every request so cases can assert on the prompt and tools.
type scriptProvider struct {
	mu       sync.Mutex
	scripts  [][]llm.Chunk
	next     int
	requests []llm.Request
	// failFirst makes the first N Stream calls fail before any event, which
	// exercises the retry path without content duplication.
	failFirst int
	// err is returned for those failures.
	err error
	// midFailAfter makes a stream fail after that many chunks, which exercises
	// the "content already seen, do not retry" branch.
	midFailAfter int
	midErr       error
	chunkDelay   time.Duration
	onStream     func(req llm.Request)
	started      chan struct{}
	startedOne   sync.Once
	// noCapture keeps benchmarks from retaining every prompt they send.
	noCapture bool
}

func newProvider(scripts ...[]llm.Chunk) *scriptProvider {
	return &scriptProvider{scripts: scripts}
}

func (p *scriptProvider) Family() llm.Family { return core.FamilyOpenAIChat }

func (p *scriptProvider) Models(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{benchModel()}, nil
}

func (p *scriptProvider) Stream(ctx context.Context, req llm.Request) (llm.Stream, error) {
	p.mu.Lock()
	if !p.noCapture {
		p.requests = append(p.requests, req)
	}
	index := p.next
	p.next++
	remainingFailures := p.failFirst
	if remainingFailures > 0 {
		p.failFirst--
	}
	delay := p.chunkDelay
	onStream := p.onStream
	scripts := p.scripts
	midFailAfter, midErr := p.midFailAfter, p.midErr
	p.mu.Unlock()

	if onStream != nil {
		onStream(req)
	}
	if p.started != nil {
		p.startedOne.Do(func() { close(p.started) })
	}
	if remainingFailures > 0 {
		err := p.err
		if err == nil {
			err = &llm.APIError{Status: 503, Code: "overloaded", Message: "try again", Retryable: true}
		}
		return nil, err
	}
	if len(scripts) == 0 {
		return &scriptStream{ctx: ctx, delay: delay}, nil
	}
	if index >= len(scripts) {
		index = len(scripts) - 1
	}
	return &scriptStream{
		ctx: ctx, chunks: scripts[index], delay: delay,
		failAfter: midFailAfter, failErr: midErr,
	}, nil
}

func (p *scriptProvider) requestCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.requests)
}

func (p *scriptProvider) request(i int) llm.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests[i]
}

func (p *scriptProvider) lastRequest() llm.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) == 0 {
		return llm.Request{}
	}
	return p.requests[len(p.requests)-1]
}

// reset restarts the script sequence, for benchmark iterations that reuse one
// provider across fresh sessions.
func (p *scriptProvider) reset() {
	p.mu.Lock()
	p.next = 0
	p.mu.Unlock()
}

type scriptStream struct {
	ctx       context.Context
	chunks    []llm.Chunk
	pos       int
	delay     time.Duration
	failAfter int
	failErr   error
}

func (s *scriptStream) Recv() (llm.Chunk, error) {
	if s.delay > 0 {
		timer := time.NewTimer(s.delay)
		select {
		case <-timer.C:
		case <-s.ctx.Done():
			timer.Stop()
			return llm.Chunk{}, s.ctx.Err()
		}
	}
	if s.failAfter > 0 && s.pos >= s.failAfter {
		err := s.failErr
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return llm.Chunk{}, err
	}
	if s.pos >= len(s.chunks) {
		return llm.Chunk{}, io.EOF
	}
	chunk := s.chunks[s.pos]
	s.pos++
	return chunk, nil
}

func (s *scriptStream) Close() error { return nil }

// ------------------------------------------------------------ interactions

// scriptInteractor records every request and answers through handler. A nil
// handler denies, matching a headless run.
type scriptInteractor struct {
	mu       sync.Mutex
	requests []core.Interaction
	handler  func(core.Interaction) core.Response
}

func (s *scriptInteractor) Request(_ context.Context, in core.Interaction) (core.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, in)
	handler := s.handler
	s.mu.Unlock()
	if handler == nil {
		return core.Response{Answered: false}, nil
	}
	return handler(in), nil
}

func (s *scriptInteractor) count(kind core.InteractionKind) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.requests {
		if r.Kind == kind {
			n++
		}
	}
	return n
}

func approveAll(core.Interaction) core.Response {
	return core.Response{Answered: true, Data: json.RawMessage(`{"decisions":[]}`)}
}

// approveCalls allows every call in the batch and remembers the decision when
// remember is set.
func approveCalls(remember bool) func(core.Interaction) core.Response {
	return func(in core.Interaction) core.Response {
		if in.Kind != core.InteractionApproval {
			return core.Response{Answered: false}
		}
		var req core.ApprovalRequest
		_ = json.Unmarshal(in.Payload, &req)
		resp := core.ApprovalResponse{}
		for _, item := range req.Items {
			resp.Decisions = append(resp.Decisions, core.ApprovalDecision{
				Call: item.Call, Allow: true, Remember: remember,
			})
		}
		raw, _ := json.Marshal(resp)
		return core.Response{Answered: true, Data: raw}
	}
}

func denyCalls() func(core.Interaction) core.Response {
	return func(in core.Interaction) core.Response {
		if in.Kind != core.InteractionApproval {
			return core.Response{Answered: false}
		}
		var req core.ApprovalRequest
		_ = json.Unmarshal(in.Payload, &req)
		resp := core.ApprovalResponse{}
		for _, item := range req.Items {
			resp.Decisions = append(resp.Decisions, core.ApprovalDecision{Call: item.Call, Allow: false})
		}
		raw, _ := json.Marshal(resp)
		return core.Response{Answered: true, Data: raw}
	}
}

func answerQuestion(answer string) func(core.Interaction) core.Response {
	return func(in core.Interaction) core.Response {
		if in.Kind != core.InteractionQuestion {
			return approveAll(in)
		}
		raw, _ := json.Marshal(core.QuestionResponse{Answer: answer})
		return core.Response{Answered: true, Data: raw}
	}
}

func reviewPlan(approved bool, feedback string) func(core.Interaction) core.Response {
	return func(in core.Interaction) core.Response {
		if in.Kind != core.InteractionPlanReview {
			return approveAll(in)
		}
		raw, _ := json.Marshal(core.PlanReviewResponse{Approved: approved, Feedback: feedback})
		return core.Response{Answered: true, Data: raw}
	}
}

// ------------------------------------------------------------------- rules

// memoryRules is the in-memory RuleStore the app replaces with SQLite.
type memoryRules struct {
	mu    sync.Mutex
	rules []policy.Rule
}

func (m *memoryRules) Rules(string, string) ([]policy.Rule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]policy.Rule(nil), m.rules...), nil
}

func (m *memoryRules) Add(_, _ string, rule policy.Rule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules = append(m.rules, rule)
	return nil
}

func (m *memoryRules) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rules)
}

// ---------------------------------------------------------------- workspace

// testTB is the part of testing.T the harness needs, so the same helpers can
// build both capability cases and benchmarks.
type testTB interface {
	Helper()
	Fatalf(format string, args ...any)
	Cleanup(func())
	TempDir() string
}

func writeWorkspaceFile(t testTB, root, rel, content string) string {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", rel, err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
	return abs
}

func readWorkspaceFile(t testTB, root, rel string) (string, error) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	return string(data), err
}

func mustReadWorkspaceFile(t testTB, root, rel string) string {
	t.Helper()
	text, err := readWorkspaceFile(t, root, rel)
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return text
}

func writeTree(t testTB, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		writeWorkspaceFile(t, root, rel, content)
	}
}

func jsonArgs(t testTB, v any) json.RawMessage {
	t.Helper()
	if raw, ok := v.(json.RawMessage); ok {
		return raw
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	return raw
}

// ------------------------------------------------------------------ fixture

type fixtureOptions struct {
	allowPrivate bool
	extra        []tool.Tool
	interact     core.Interactor
	env          func(*fixture) tool.Env
}

// fixture is the tool-level harness: one workspace, the builtin registry and a
// shared read state, which is exactly what a session gives its tools.
type fixture struct {
	t        testTB
	root     string
	memory   string
	registry *tool.Registry
	set      *tool.ToolSet
	state    *tool.ReadState
	tasks    *tasks.Registry
	blobs    store.BlobStore
	interact core.Interactor
	buildEnv func(*fixture) tool.Env
}

func newFixture(t testTB, opts fixtureOptions) *fixture {
	t.Helper()
	mem := store.NewMemory()
	f := &fixture{
		t: t, root: t.TempDir(), memory: filepath.Join(t.TempDir(), "memory"),
		registry: tool.NewRegistry(), state: tool.NewReadState(),
		tasks: tasks.New(t.TempDir()), blobs: mem.Blobs(),
		interact: opts.interact, buildEnv: opts.env,
	}
	if err := tools.RegisterWith(f.registry, tools.Options{AllowPrivateHosts: opts.allowPrivate}); err != nil {
		t.Fatalf("register builtins: %v", err)
	}
	for _, extra := range opts.extra {
		if err := f.registry.Add(extra); err != nil {
			t.Fatalf("register extra tool: %v", err)
		}
	}
	f.set = tool.Resolve(f.registry, nil, nil)
	return f
}

func (f *fixture) env() tool.Env {
	if f.buildEnv != nil {
		return f.buildEnv(f)
	}
	return tool.Env{
		WorkspaceRoot: f.root,
		MemoryDir:     f.memory,
		ReadStates:    f.state,
		Tools:         f.set,
		Blobs:         f.blobs,
		Tasks:         f.tasks,
		Interact:      f.interact,
	}
}

func (f *fixture) entry(canonical tool.ID) tool.Entry {
	f.t.Helper()
	for _, entry := range f.set.Entries {
		if entry.Canonical == canonical {
			return entry
		}
	}
	f.t.Fatalf("tool %s is not registered", canonical)
	return tool.Entry{}
}

// call runs one tool through Plan and Run, the same two phases the executor
// drives, without the permission layer.
func (f *fixture) call(canonical tool.ID, args any) tool.Result {
	f.t.Helper()
	entry := f.entry(canonical)
	env := f.env()
	raw := jsonArgs(f.t, args)
	plan, err := entry.Tool.Plan(context.Background(), env, raw)
	if err != nil {
		f.t.Fatalf("plan %s: %v", canonical, err)
	}
	res, err := entry.Tool.Run(context.Background(), env, tool.Call{
		ID: core.NewCallID(), Name: entry.Model, Args: raw,
	}, plan)
	if err != nil {
		f.t.Fatalf("run %s: %v", canonical, err)
	}
	return res
}

func resultText(res tool.Result) string {
	var b strings.Builder
	for _, part := range res.Content {
		if part.Kind == core.PartText {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

// changeRewinder is the same adapter the app puts between the change tracker
// and the session actor's narrower restore contract.
type changeRewinder struct{ tracker *change.Tracker }

func (c changeRewinder) PlanRestore(ctx context.Context, turn core.TurnID) (session.RestorePlan, error) {
	plan, err := c.tracker.PlanRestore(ctx, turn)
	if err != nil {
		return session.RestorePlan{}, err
	}
	out := session.RestorePlan{
		Turn: plan.Turn, Snapshot: plan.Snapshot, Degraded: plan.Degraded,
		Irreversible: plan.Irreversible,
	}
	for _, f := range plan.Exact {
		out.Exact = append(out.Exact, session.RestoreFile{Path: f.Path, Existed: f.Pre.Existed, Hash: f.Pre.Hash})
	}
	for _, conflict := range plan.Conflicts {
		out.Conflicts = append(out.Conflicts, session.RestoreConflict{
			Path: conflict.Path, CurrentHash: conflict.CurrentHash, PostHash: conflict.PostHash,
		})
	}
	return out, nil
}

func (c changeRewinder) Restore(ctx context.Context, turn core.TurnID, keep map[string]bool) (session.RestoreResult, error) {
	res, err := c.tracker.Restore(ctx, turn, keep)
	if err != nil {
		return session.RestoreResult{}, err
	}
	return session.RestoreResult{Restored: res.Restored, Skipped: res.Skipped}, nil
}

// ------------------------------------------------------------------- agents

type agentOptions struct {
	scripts [][]llm.Chunk
	// provider is the scripted model; llmProvider is a real model for the
	// opt-in live pass. Exactly one of them is used.
	provider    *scriptProvider
	llmProvider llm.Provider
	mode        string
	maxSteps    int
	hooks       *hook.Set
	seedRules   []policy.Rule
	interact    core.Interactor
	summarize   prompt.SummarizeFunc
	// tracker builds the change tracker once the workspace exists.
	tracker   func(root string) exec.Tracker
	rewinder  session.Rewinder
	spawner   tool.Spawner
	allow     []tool.ID
	deny      []tool.ID
	static    []string
	skills    prompt.SkillSource
	loader    tool.SkillLoader
	extra     []tool.Tool
	model     llm.ModelInfo
	timeout   time.Duration
	noBuiltin bool
	// seed writes events before the actor opens, for recovery and compaction
	// cases that need a specific starting log. root is the workspace.
	seed func(root string, log *store.Memory, id core.SessionID)
}

// agentHarness is the end-to-end harness: a real Runtime, actor, executor and
// builtin tool set over an in-memory log, with the model scripted.
type agentHarness struct {
	t        testTB
	id       core.SessionID
	root     string
	provider *scriptProvider
	log      *store.Memory
	rt       *agent.Runtime
	actor    *session.Actor
	interact *scriptInteractor
	hooks    *hook.Set
	rules    *memoryRules
	tasks    *tasks.Registry
	model    llm.ModelInfo
	timeout  time.Duration
	closed   bool
}

func newAgentHarness(t testTB, opts agentOptions) *agentHarness {
	t.Helper()
	var scripted *scriptProvider
	provider := opts.llmProvider
	if provider == nil {
		scripted = opts.provider
		if scripted == nil {
			scripted = newProvider(opts.scripts...)
		}
		provider = scripted
	}
	model := opts.model
	if model.ID == "" {
		model = benchModel()
	}
	timeout := opts.timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	h := &agentHarness{
		t: t, id: core.NewSessionID(), root: t.TempDir(), provider: scripted,
		log: store.NewMemory(), interact: &scriptInteractor{},
		model: model, timeout: timeout,
	}
	if opts.interact != nil {
		if scripted, ok := opts.interact.(*scriptInteractor); ok {
			h.interact = scripted
		} else {
			h.interact = &scriptInteractor{handler: func(in core.Interaction) core.Response {
				resp, _ := opts.interact.Request(context.Background(), in)
				return resp
			}}
		}
	}
	h.hooks = opts.hooks
	if h.hooks == nil {
		h.hooks = hook.NewSet(hook.Options{})
	}
	h.rules = &memoryRules{rules: append([]policy.Rule(nil), opts.seedRules...)}
	h.tasks = tasks.New(t.TempDir())

	registry := tool.NewRegistry()
	if !opts.noBuiltin {
		if err := tools.Register(registry); err != nil {
			t.Fatalf("register builtins: %v", err)
		}
	}
	for _, extra := range opts.extra {
		if err := registry.Add(extra); err != nil {
			t.Fatalf("register extra tool: %v", err)
		}
	}
	mem := h.log
	cfg := agent.Config{
		Provider: provider, Model: model,
		System: "You are the Veylo benchmark agent. Use tools when asked.",
		Static: opts.static,
		Skills: opts.skills,
		Bounds: policy.Boundaries{
			WorkspaceRoot: h.root,
			Protected:     []string{filepath.Join(h.root, ".git")},
		},
		MaxSteps:   opts.maxSteps,
		AllowTools: opts.allow,
		DenyTools:  opts.deny,
	}
	deps := agent.Deps{
		Log: mem, Snapshots: mem, Drafts: mem.Drafts(), Blobs: mem.Blobs(),
		Tools: registry, Interact: h.interact, Hooks: h.hooks, Rules: h.rules,
		Tasks: h.tasks, Summarize: opts.summarize,
		Rewinder: opts.rewinder, Spawner: opts.spawner,
		MemoryDir: filepath.Join(t.TempDir(), "memory"),
		Skills:    opts.loader,
	}
	if opts.tracker != nil {
		tracker := opts.tracker(h.root)
		deps.Changes = tracker
		if deps.Rewinder == nil {
			switch rewinder := tracker.(type) {
			case *change.Tracker:
				deps.Rewinder = changeRewinder{tracker: rewinder}
			case session.Rewinder:
				deps.Rewinder = rewinder
			}
		}
	}
	h.rt = agent.NewRuntime(cfg, deps)
	if opts.seed != nil {
		opts.seed(h.root, mem, h.id)
	}
	actor, err := h.rt.Open(context.Background(), h.id)
	if err != nil {
		t.Fatalf("open session: %v", err)
	}
	h.actor = actor
	t.Cleanup(func() { h.close() })
	return h
}

// reopen simulates an app restart: the actor closes (persisting a projection
// snapshot) and a new actor opens the same log and stores.
func (h *agentHarness) reopen() {
	h.t.Helper()
	h.actor.Close()
	actor, err := h.rt.Open(context.Background(), h.id)
	if err != nil {
		h.t.Fatalf("reopen session: %v", err)
	}
	h.actor = actor
	h.closed = false
}

// freshSession closes the current actor and opens an empty session on the same
// runtime. Benchmarks use it so each measured turn starts without accumulated
// history; the provider is reset too.
func (h *agentHarness) freshSession() {
	h.t.Helper()
	h.actor.Close()
	h.id = core.NewSessionID()
	if h.provider != nil {
		h.provider.reset()
	}
	actor, err := h.rt.Open(context.Background(), h.id)
	if err != nil {
		h.t.Fatalf("open fresh session: %v", err)
	}
	h.actor = actor
	h.closed = false
}

func (h *agentHarness) close() {
	if h.closed {
		return
	}
	h.closed = true
	h.actor.Close()
}

type outcome struct {
	events []core.SessionEvent
	proj   session.Projection
}

// submit runs one user turn and waits for its turn.ended event.
func (h *agentHarness) submit(text, mode string) *outcome {
	h.t.Helper()
	ctx := context.Background()
	before, err := h.log.Head(ctx, h.actor.ID())
	if err != nil {
		h.t.Fatalf("head: %v", err)
	}
	// Subscribe before submitting: waiting on the actor's own signal keeps the
	// measured turn latency free of polling sleeps.
	sub := h.actor.Subscribe(session.SubOptions{From: before, Internal: true})
	defer sub.Close()
	if err := h.actor.Submit(ctx, session.TurnInput{
		Text: text, Mode: mode, Workspace: h.root,
	}); err != nil {
		h.t.Fatalf("submit %q: %v", text, err)
	}
	events := waitTurnSubscription(h.t, sub, h.log, h.actor.ID(), before, h.timeout)
	return &outcome{events: events, proj: h.actor.Snapshot()}
}

// submitAndWait is submit without failing the test when the runner rejects the
// prompt (a hook may deny it on purpose).
func (h *agentHarness) submitExpectingError(text, mode string) error {
	return h.actor.Submit(context.Background(), session.TurnInput{
		Text: text, Mode: mode, Workspace: h.root,
	})
}

// waitTurn blocks until the current session finishes a turn and returns every
// event since after. It is used by benchmarks that submit concurrently.
func (h *agentHarness) waitTurn(after uint64) []core.SessionEvent {
	h.t.Helper()
	sub := h.actor.Subscribe(session.SubOptions{From: after, Internal: true})
	defer sub.Close()
	return waitTurnSubscription(h.t, sub, h.log, h.actor.ID(), after, h.timeout)
}

func waitTurnSubscription(t testTB, sub *session.Subscription, log *store.Memory, id core.SessionID, after uint64, timeout time.Duration) []core.SessionEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for {
		batch, err := sub.Next(ctx)
		if err != nil {
			events, _ := log.Read(context.Background(), id, after, 0)
			t.Fatalf("turn did not finish within %s (%d new events): %v", timeout, len(events), err)
		}
		for _, e := range batch.Events {
			if e.Type != core.TypeTurnEnded {
				continue
			}
			events, err := log.Read(context.Background(), id, after, 0)
			if err != nil {
				t.Fatalf("read log: %v", err)
			}
			return events
		}
	}
}

func (o *outcome) ofType(kind core.SessionEventType) []core.SessionEvent {
	var out []core.SessionEvent
	for _, e := range o.events {
		if e.Type == kind {
			out = append(out, e)
		}
	}
	return out
}

func (o *outcome) decode(t *testing.T, kind core.SessionEventType) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, 0)
	for _, e := range o.ofType(kind) {
		out = append(out, e.Payload)
	}
	return out
}

func (o *outcome) toolFinished(t *testing.T) []core.ToolFinishedData {
	t.Helper()
	var out []core.ToolFinishedData
	for _, raw := range o.decode(t, core.TypeToolFinished) {
		var data core.ToolFinishedData
		if err := json.Unmarshal(raw, &data); err != nil {
			t.Fatalf("decode tool.finished: %v", err)
		}
		out = append(out, data)
	}
	return out
}

func (o *outcome) toolText(t *testing.T, name string) string {
	t.Helper()
	for _, data := range o.toolFinished(t) {
		if data.Name != name || data.Result == nil {
			continue
		}
		var b strings.Builder
		for _, part := range data.Result.Message.Parts {
			if part.Kind == core.PartText {
				b.WriteString(part.Text)
			}
		}
		return b.String()
	}
	return ""
}

func (o *outcome) assistantText() string {
	var b strings.Builder
	for _, m := range o.proj.Messages {
		if m.Role != core.RoleAssistant {
			continue
		}
		for _, part := range m.Parts {
			if part.Kind == core.PartText {
				b.WriteString(part.Text)
			}
		}
	}
	return b.String()
}

func (o *outcome) userMessages() []string {
	var out []string
	for _, m := range o.proj.Messages {
		if m.Role != core.RoleUser {
			continue
		}
		var b strings.Builder
		for _, p := range m.Parts {
			if p.Kind == core.PartText {
				b.WriteString(p.Text)
			}
		}
		out = append(out, b.String())
	}
	return out
}

func (o *outcome) reminders() []string {
	var out []string
	for _, e := range o.ofType(core.TypeMessageReminder) {
		var data core.MessageData
		if json.Unmarshal(e.Payload, &data) != nil {
			continue
		}
		for _, p := range data.Message.Parts {
			if p.Kind == core.PartText {
				out = append(out, p.Text)
			}
		}
	}
	return out
}

func (o *outcome) status() string { return o.proj.TurnStatus }

func countType(events []core.SessionEvent, kind core.SessionEventType) int {
	n := 0
	for _, e := range events {
		if e.Type == kind {
			n++
		}
	}
	return n
}

// ------------------------------------------------------------- extras

// rawJSON is the test-side must-marshal.
func rawJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// fakeSpawner records the child spec the task tool requested and returns a
// canned report, so subagent plumbing is testable without the app's spawner.
type fakeSpawner struct {
	mu      sync.Mutex
	specs   []tool.ChildSpec
	report  string
	err     error
	delay   time.Duration
	childID core.SessionID
	waited  bool
}

func (s *fakeSpawner) Spawn(ctx context.Context, spec tool.ChildSpec) (tool.Child, error) {
	s.mu.Lock()
	s.specs = append(s.specs, spec)
	s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	id := s.childID
	if id == "" {
		id = core.NewSessionID()
	}
	return &fakeChild{id: id, report: s.report, delay: s.delay, parent: s, ctx: ctx}, nil
}

func (s *fakeSpawner) lastSpec() tool.ChildSpec {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.specs) == 0 {
		return tool.ChildSpec{}
	}
	return s.specs[len(s.specs)-1]
}

type fakeChild struct {
	id     core.SessionID
	report string
	delay  time.Duration
	parent *fakeSpawner
	ctx    context.Context
}

func (c *fakeChild) Session() core.SessionID { return c.id }

func (c *fakeChild) Wait(ctx context.Context) (tool.Result, error) {
	if c.delay > 0 {
		timer := time.NewTimer(c.delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return tool.Result{}, ctx.Err()
		}
	}
	c.parent.mu.Lock()
	c.parent.waited = true
	c.parent.mu.Unlock()
	return tool.TextResult(c.report), nil
}

// fakeSkills implements both the prompt catalog source and the on-demand
// loader.
type fakeSkills struct {
	bodies map[string]string
}

func (s *fakeSkills) Listing(string) string {
	names := s.SkillNames("")
	if len(names) == 0 {
		return ""
	}
	return "# Available skills\n" + strings.Join(names, ", ")
}

func (s *fakeSkills) SkillNames(string) []string {
	names := make([]string, 0, len(s.bodies))
	for name := range s.bodies {
		names = append(names, name)
	}
	return names
}

func (s *fakeSkills) LoadSkill(_, name string) (string, bool) {
	body, ok := s.bodies[name]
	return body, ok
}

// seedConversation writes a finished turn with one call per assistant message
// and large results. The projection is the only thing that matters here:
// compaction and session recovery both read the log, never in-memory state.
func seedConversation(t *testing.T, log *store.Memory, id core.SessionID, toolCalls, resultBytes int) core.TurnID {
	t.Helper()
	turn := core.NewTurnID()
	body := strings.Repeat("x", resultBytes)
	var events []core.SessionEvent
	events = append(events,
		core.SessionEvent{Type: core.TypeMessageUser, Payload: rawJSON(core.MessageData{Message: core.Message{
			Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "seed question"}},
		}})},
		core.SessionEvent{Type: core.TypeTurnStarted, Turn: turn, Payload: rawJSON(core.TurnStartedData{Model: "bench-model", Mode: "auto"})},
	)
	for i := 0; i < toolCalls; i++ {
		callID := core.NewCallID()
		assistant := core.Message{Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartText, Text: "step"},
			{Kind: core.PartToolCall, Call: &core.ToolCall{
				ID: callID, Name: "read", Canonical: "builtin/fs/read", Args: json.RawMessage(`{"file_path":"seed.txt"}`),
			}},
		}}
		events = append(events,
			core.SessionEvent{Type: core.TypeMessageAssistant, Turn: turn, Payload: rawJSON(core.MessageData{Message: assistant})},
			core.SessionEvent{Type: core.TypeToolFinished, Turn: turn, Payload: rawJSON(core.ToolFinishedData{
				Call: callID, Name: "read", Status: "ok", Executed: core.ExecutedNo,
				Result: &core.MessageData{Message: core.Message{
					Role: core.RoleTool, Parts: []core.Part{{Kind: core.PartText, Text: body}},
				}},
			})},
		)
	}
	events = append(events, core.SessionEvent{
		Type: core.TypeTurnEnded, Turn: turn, Payload: rawJSON(core.TurnEndedData{Status: "completed"}),
	})
	if err := log.Append(context.Background(), id, core.Chain(events)); err != nil {
		t.Fatalf("seed log: %v", err)
	}
	return turn
}

// seedOpenTurn writes a turn that died after one call started and one call was
// never started. Opening the session must repair it.
func seedOpenTurn(t *testing.T, log *store.Memory, id core.SessionID) (startedCall, untouchedCall core.CallID) {
	t.Helper()
	turn := core.NewTurnID()
	startedCall, untouchedCall = core.NewCallID(), core.NewCallID()
	assistant := core.Message{Role: core.RoleAssistant, Parts: []core.Part{
		{Kind: core.PartText, Text: "working"},
		{Kind: core.PartToolCall, Call: &core.ToolCall{ID: startedCall, Name: "write", Canonical: "builtin/fs/write", Args: json.RawMessage(`{"file_path":"a.txt","content":"x"}`)}},
		{Kind: core.PartToolCall, Call: &core.ToolCall{ID: untouchedCall, Name: "read", Canonical: "builtin/fs/read", Args: json.RawMessage(`{"file_path":"a.txt"}`)}},
	}}
	events := []core.SessionEvent{
		{Type: core.TypeMessageUser, Payload: rawJSON(core.MessageData{Message: core.Message{
			Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "do it"}},
		}})},
		{Type: core.TypeTurnStarted, Turn: turn, Payload: rawJSON(core.TurnStartedData{Model: "bench-model", Mode: "auto"})},
		{Type: core.TypeMessageAssistant, Turn: turn, Payload: rawJSON(core.MessageData{Message: assistant})},
		{Type: core.TypeToolStarted, Turn: turn, Payload: rawJSON(core.ToolStartedData{Call: startedCall, Name: "write"})},
	}
	if err := log.Append(context.Background(), id, core.Chain(events)); err != nil {
		t.Fatalf("seed open turn: %v", err)
	}
	return startedCall, untouchedCall
}

// assertTurnProtocol checks the two hard invariants: every model call has
// exactly one result and every started turn is ended.
func assertTurnProtocol(t *testing.T, events []core.SessionEvent) {
	t.Helper()
	calls := map[core.CallID]int{}
	results := map[core.CallID]int{}
	startedTurns := map[core.TurnID]int{}
	endedTurns := map[core.TurnID]int{}
	lastSeq := uint64(0)
	for _, e := range events {
		if e.Seq <= lastSeq && e.Seq != 0 {
			failCase("event sequence is not increasing: %d after %d", e.Seq, lastSeq)
		}
		lastSeq = e.Seq
		if e.Type == core.TypeTurnStarted {
			startedTurns[e.Turn]++
		}
		if e.Type == core.TypeTurnEnded {
			endedTurns[e.Turn]++
		}
		if e.Type == core.TypeMessageAssistant {
			var data core.MessageData
			if json.Unmarshal(e.Payload, &data) != nil {
				failCase("assistant payload is not valid JSON")
			}
			for _, part := range data.Message.Parts {
				if part.Kind == core.PartToolCall && part.Call != nil {
					calls[part.Call.ID]++
				}
			}
		}
		if e.Type == core.TypeToolFinished {
			var data core.ToolFinishedData
			if json.Unmarshal(e.Payload, &data) != nil {
				failCase("tool.finished payload is not valid JSON")
			}
			results[data.Call]++
		}
	}
	for call, n := range calls {
		if n != 1 {
			failCase("call %s appears %d times in assistant messages", call, n)
		}
		if results[call] != 1 {
			failCase("call %s has %d results, want exactly one", call, results[call])
		}
	}
	for call, n := range results {
		if calls[call] == 0 {
			failCase("result for orphan call %s", call)
		}
		if n != 1 {
			failCase("call %s has %d results", call, n)
		}
	}
	for turn, n := range startedTurns {
		if endedTurns[turn] != n {
			failCase("turn %s started %d times and ended %d times", turn, n, endedTurns[turn])
		}
	}
}

// caseFailure is a failed assertion carrying its own message, so the report
// can show what broke without parsing go test output.
type caseFailure string

// failCase aborts the current capability case. runCapabilities recovers it,
// marks the subtest failed and stores the message in the report.
func failCase(format string, args ...any) {
	panic(caseFailure(fmt.Sprintf(format, args...)))
}

func require(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		failCase(format, args...)
	}
}

func requireContains(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		failCase("expected %q in:\n%s", want, text)
	}
}

func requireNotContains(t *testing.T, text, want string) {
	t.Helper()
	if strings.Contains(text, want) {
		failCase("did not expect %q in:\n%s", want, text)
	}
}

func requireEq[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		failCase("got %v, want %v", got, want)
	}
}

// ------------------------------------------------------------- capabilities

// capabilityCase is one deterministic scenario in the capability matrix.
type capabilityCase struct {
	ID       string
	Category string
	Ref      string
	Title    string
	Weight   int
	Run      func(t *testing.T) string
}

// capabilityRegistry collects results across subtests. It is a local value
// passed by pointer, never package state.
type capabilityRegistry struct {
	mu      sync.Mutex
	started time.Time
	cases   []CaseResult
}

func (r *capabilityRegistry) record(result CaseResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cases = append(r.cases, result)
}

func (r *capabilityRegistry) results() []CaseResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]CaseResult(nil), r.cases...)
}

// runCapabilities executes the matrix. A failed case does not stop the suite;
// the report needs the whole picture, not the first failure.
// runCase turns a caseFailure panic back into a normal subtest failure plus a
// reportable detail string.
func runCase(t *testing.T, fn func(*testing.T) string) (detail string) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			failure, ok := r.(caseFailure)
			if !ok {
				panic(r)
			}
			t.Errorf("%s", string(failure))
			detail = string(failure)
		}
	}()
	return fn(t)
}

func runCapabilities(t *testing.T, cases []capabilityCase) {
	t.Helper()
	reg := &capabilityRegistry{started: time.Now()}
	for _, c := range cases {
		c := c
		t.Run(c.ID, func(t *testing.T) {
			start := time.Now()
			detail := ""
			status := "pass"
			// Record from Cleanup: it still runs when the case calls Fatalf,
			// which is the only way a failed case reaches the report.
			t.Cleanup(func() {
				if t.Skipped() {
					status = "skip"
				} else if t.Failed() {
					status = "fail"
				}
				reg.record(CaseResult{
					ID: c.ID, Category: c.Category, Ref: c.Ref, Title: c.Title,
					Weight: c.Weight, Status: status, Detail: detail,
					Duration: float64(time.Since(start).Microseconds()) / 1000,
				})
			})
			detail = runCase(t, c.Run)
		})
	}
	out := os.Getenv("AGENT_BENCH_OUT")
	if out == "" {
		return
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatalf("create %s: %v", out, err)
	}
	report := CapabilityEnvelope{
		SuiteVersion: SuiteVersion,
		GeneratedAt:  time.Now().UTC(),
		Environment: Environment{
			OS: runtime.GOOS, Arch: runtime.GOARCH, NumCPU: runtime.NumCPU(),
			GoVersion: runtime.Version(),
		},
		Cases:    reg.results(),
		Duration: float64(time.Since(reg.started).Microseconds()) / 1000,
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("marshal capability report: %v", err)
	}
	if err := os.WriteFile(filepath.Join(out, "capabilities.json"), data, 0o644); err != nil {
		t.Fatalf("write capability report: %v", err)
	}
	passed := 0
	for _, c := range reg.results() {
		if c.Status == "pass" {
			passed++
		}
	}
	fmt.Printf("capabilities: %d/%d passed in %s (json: %s)\n", passed, len(reg.results()), time.Since(reg.started).Truncate(time.Millisecond), filepath.Join(out, "capabilities.json"))
}
