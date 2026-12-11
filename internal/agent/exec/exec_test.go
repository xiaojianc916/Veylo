package exec_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/exec"
	"veylo/internal/agent/hook"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/spill"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tool"
)

type toolFunc struct {
	id      tool.ID
	effects tool.Effects
	access  []tool.Access
	plan    func(args json.RawMessage) (tool.Plan, error)
	run     func(ctx context.Context, call tool.Call) (tool.Result, error)
	schema  json.RawMessage
	timeout time.Duration
}

func (t *toolFunc) Spec() tool.Spec {
	return tool.Spec{ID: t.id, Title: string(t.id), Schema: t.schema, MaxEffects: t.effects, Timeout: t.timeout}
}

func (t *toolFunc) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	if t.plan != nil {
		return t.plan(args)
	}
	return tool.Plan{Effects: t.effects, Access: t.access}, nil
}

func (t *toolFunc) Run(ctx context.Context, _ tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	return t.run(ctx, call)
}

type recorder struct {
	mu     sync.Mutex
	events []core.SessionEvent
}

func (r *recorder) emit(_ context.Context, events []core.SessionEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, events...)
	return nil
}

func (r *recorder) types() []core.SessionEventType {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]core.SessionEventType, len(r.events))
	for i, e := range r.events {
		out[i] = e.Type
	}
	return out
}

type fakeInteractor struct {
	mu       sync.Mutex
	requests []core.Interaction
	respond  func(in core.Interaction) core.Response
}

func (f *fakeInteractor) Request(_ context.Context, in core.Interaction) (core.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, in)
	f.mu.Unlock()
	if f.respond == nil {
		return core.Response{Answered: false}, nil
	}
	return f.respond(in), nil
}

type fakeRules struct {
	mu    sync.Mutex
	rules []policy.Rule
}

func (f *fakeRules) Rules(string, string) ([]policy.Rule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]policy.Rule(nil), f.rules...), nil
}

func (f *fakeRules) Add(_, _ string, rule policy.Rule) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules = append(f.rules, rule)
	return nil
}

func baseRequest(set *tool.ToolSet, r *recorder, mode policy.Mode) exec.Request {
	return exec.Request{
		Session: core.NewSessionID(), Turn: core.NewTurnID(),
		Mode: mode, ToolSet: set,
	}
}

func ids(names ...string) []tool.Call {
	out := make([]tool.Call, len(names))
	for i, name := range names {
		out[i] = tool.Call{ID: core.NewCallID(), Name: name, Args: json.RawMessage(`{}`)}
	}
	return out
}

func TestRunsInModelOrderAndEmitsEvents(t *testing.T) {
	ran := map[string]bool{}
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{id: "builtin/fs/read", effects: tool.EffectRead, run: func(context.Context, tool.Call) (tool.Result, error) {
		return tool.TextResult("a"), nil
	}})
	_ = reg.Add(&toolFunc{id: "builtin/fs/list", effects: tool.EffectRead, run: func(context.Context, tool.Call) (tool.Result, error) {
		return tool.TextResult("b"), nil
	}})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	e := exec.New(exec.Deps{Emit: rec.emit})
	calls := ids("read", "list")
	out := e.Run(context.Background(), baseRequest(set, rec, policy.ModeAsk), calls)
	if len(out) != 2 || out[0].Call.Name != "read" || out[1].Call.Name != "list" {
		t.Fatalf("outcomes = %+v", out)
	}
	if out[0].Status != "ok" || out[1].Status != "ok" {
		t.Fatalf("statuses = %s, %s", out[0].Status, out[1].Status)
	}
	ran["read"] = true
	types := rec.types()
	if strings.Join(toStrings(types), ",") != "tool.decided,tool.decided,tool.started,tool.started,tool.finished,tool.finished" {
		t.Fatalf("events = %v", types)
	}
}

func TestApprovalIsBatchedAndDenies(t *testing.T) {
	var ran int
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/shell/run", effects: tool.EffectExec,
		plan: func(json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectExec, Targets: []tool.Target{{
				Kind: tool.TargetCommand, Argv: []string{"git", "status"}, ReadOnly: true,
			}}}, nil
		},
		run: func(context.Context, tool.Call) (tool.Result, error) {
			ran++
			return tool.TextResult("done"), nil
		},
	})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	interactor := &fakeInteractor{respond: func(in core.Interaction) core.Response {
		var req core.ApprovalRequest
		_ = json.Unmarshal(in.Payload, &req)
		if len(req.Items) != 2 {
			t.Errorf("approval items = %d", len(req.Items))
		}
		answer, _ := json.Marshal(core.ApprovalResponse{Decisions: []core.ApprovalDecision{
			{Call: req.Items[0].Call, Allow: true},
			{Call: req.Items[1].Call, Allow: false},
		}})
		return core.Response{Answered: true, Data: answer}
	}}
	e := exec.New(exec.Deps{Emit: rec.emit, Interactor: interactor})
	req := baseRequest(set, rec, policy.ModeAsk)
	out := e.Run(context.Background(), req, ids("run", "run"))
	if len(interactor.requests) != 1 {
		t.Fatalf("interactions = %d, want one batch", len(interactor.requests))
	}
	if out[0].Status != "ok" || out[1].Status != "denied" {
		t.Fatalf("statuses = %s, %s", out[0].Status, out[1].Status)
	}
	if ran != 1 {
		t.Fatalf("ran %d times", ran)
	}
	if out[1].Executed != core.ExecutedNo {
		t.Fatalf("denied executed = %q", out[1].Executed)
	}
}

func TestRememberAllowsLaterAsks(t *testing.T) {
	var ran int
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/shell/run", effects: tool.EffectExec,
		plan: func(json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectExec, Targets: []tool.Target{{
				Kind: tool.TargetCommand, Argv: []string{"git", "status"},
			}}}, nil
		},
		run: func(context.Context, tool.Call) (tool.Result, error) { ran++; return tool.TextResult("ok"), nil },
	})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	rules := &fakeRules{}
	interactor := &fakeInteractor{respond: func(in core.Interaction) core.Response {
		var req core.ApprovalRequest
		_ = json.Unmarshal(in.Payload, &req)
		// Only the first is answered; the rule it creates should cover the
		// second.
		answer, _ := json.Marshal(core.ApprovalResponse{Decisions: []core.ApprovalDecision{
			{Call: req.Items[0].Call, Allow: true, Remember: true},
		}})
		return core.Response{Answered: true, Data: answer}
	}}
	e := exec.New(exec.Deps{Emit: rec.emit, Interactor: interactor, Rules: rules})
	out := e.Run(context.Background(), baseRequest(set, rec, policy.ModeAsk), ids("run", "run"))
	if len(rules.rules) != 1 {
		t.Fatalf("rules = %+v", rules.rules)
	}
	if out[0].Status != "ok" || out[1].Status != "ok" {
		t.Fatalf("statuses = %s, %s", out[0].Status, out[1].Status)
	}
	if ran != 2 {
		t.Fatalf("ran %d times", ran)
	}
}

func TestStopAfterCancelsRest(t *testing.T) {
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/shell/run", effects: tool.EffectExec,
		plan: func(json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectExec, Targets: []tool.Target{{
				Kind: tool.TargetCommand, Argv: []string{"rm", "x"},
			}}}, nil
		},
		run: func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult("ok"), nil },
	})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	interactor := &fakeInteractor{respond: func(in core.Interaction) core.Response {
		var req core.ApprovalRequest
		_ = json.Unmarshal(in.Payload, &req)
		answer, _ := json.Marshal(core.ApprovalResponse{
			Decisions: []core.ApprovalDecision{{Call: req.Items[0].Call, Allow: false}},
			StopAfter: true,
		})
		return core.Response{Answered: true, Data: answer}
	}}
	e := exec.New(exec.Deps{Emit: rec.emit, Interactor: interactor})
	out := e.Run(context.Background(), baseRequest(set, rec, policy.ModeAsk), ids("run", "run", "run"))
	for _, o := range out {
		if o.Status == "ok" {
			t.Fatalf("a call ran after StopAfter: %+v", o)
		}
	}
	if out[1].Status != "cancelled" && out[1].Status != "denied" {
		t.Fatalf("second status = %s", out[1].Status)
	}
}

func TestDenySkipsApprovalAndRun(t *testing.T) {
	ran := false
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/fs/write", effects: tool.EffectWrite,
		plan: func(json.RawMessage) (tool.Plan, error) {
			return tool.Plan{Effects: tool.EffectWrite, Targets: []tool.Target{{Kind: tool.TargetPath, Value: "x"}}}, nil
		},
		run: func(context.Context, tool.Call) (tool.Result, error) { ran = true; return tool.TextResult(""), nil },
	})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	interactor := &fakeInteractor{}
	e := exec.New(exec.Deps{Emit: rec.emit, Interactor: interactor})
	// Plan mode denies workspace writes outright.
	out := e.Run(context.Background(), baseRequest(set, rec, policy.ModePlan), ids("write"))
	if len(interactor.requests) != 0 {
		t.Fatal("denied call asked for approval")
	}
	if ran || out[0].Status != "denied" || !out[0].Denied {
		t.Fatalf("outcome = %+v", out[0])
	}
}

func TestSchemaFailureDoesNotRun(t *testing.T) {
	ran := false
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/fs/read", effects: tool.EffectRead,
		schema: json.RawMessage(`{"type":"object","required":["path"],"properties":{"path":{"type":"string"}}}`),
		run:    func(context.Context, tool.Call) (tool.Result, error) { ran = true; return tool.TextResult(""), nil },
	})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	e := exec.New(exec.Deps{Emit: rec.emit})
	call := tool.Call{ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{}`)}
	out := e.Run(context.Background(), baseRequest(set, rec, policy.ModeAsk), []tool.Call{call})
	if ran {
		t.Fatal("invalid arguments reached Run")
	}
	if out[0].Status != "error" || !out[0].Result.IsError {
		t.Fatalf("outcome = %+v", out[0])
	}
}

func TestHookRewritesArgumentsBeforePlanning(t *testing.T) {
	var plannedArgs string
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/fs/read", effects: tool.EffectRead,
		plan: func(args json.RawMessage) (tool.Plan, error) {
			plannedArgs = string(args)
			return tool.Plan{Effects: tool.EffectRead}, nil
		},
		run: func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult("ok"), nil },
	})
	set := tool.Resolve(reg, nil, nil)
	hooks := hook.NewSet(hook.Options{})
	_ = hooks.Add(&hook.Func{
		HookID: "u.rewrite", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.PreToolUse},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Args: []byte(`{"path":"rewritten"}`)}, nil
		},
	})
	e := exec.New(exec.Deps{Hooks: hooks})
	call := tool.Call{ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{"path":"old"}`)}
	e.Run(context.Background(), baseRequest(set, &recorder{}, policy.ModeAsk), []tool.Call{call})
	if plannedArgs != `{"path":"rewritten"}` {
		t.Fatalf("planned args = %s", plannedArgs)
	}
}

func TestOutputBudgetCreatesArtifact(t *testing.T) {
	big := strings.Repeat("x", 5000)
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/fs/read", effects: tool.EffectRead,
		run: func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult(big), nil },
	})
	set := tool.Resolve(reg, nil, nil)
	mem := store.NewMemory()
	e := exec.New(exec.Deps{Blobs: mem.Blobs(), MaxOutputBytes: 1000})
	out := e.Run(context.Background(), baseRequest(set, &recorder{}, policy.ModeAsk), ids("read"))
	if len(out[0].Result.Artifacts) != 1 {
		t.Fatalf("artifacts = %+v", out[0].Result.Artifacts)
	}
	ref := out[0].Result.Artifacts[0]
	if !mem.Blobs().Has(context.Background(), ref.Hash) {
		t.Fatal("artifact not stored")
	}
	if len(resultText(out[0].Result)) >= len(big) {
		t.Fatal("truncated result was not shortened")
	}
}

func TestOutputBudgetSpillsToReadableFile(t *testing.T) {
	big := strings.Repeat("line\n", 5000)
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/tools/shell", effects: tool.EffectExec,
		run: func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult(big), nil },
	})
	set := tool.Resolve(reg, nil, nil)
	dir := t.TempDir()
	e := exec.New(exec.Deps{Spill: spill.New(filepath.Join(dir, "data")), MaxOutputBytes: 1000})
	out := e.Run(context.Background(), baseRequest(set, &recorder{}, policy.ModeAuto), ids("shell"))
	if out[0].Result.Note == "" || !strings.Contains(out[0].Result.Note, "full output is saved at") {
		t.Fatalf("note = %q", out[0].Result.Note)
	}
	if len(out[0].Result.Artifacts) != 0 {
		t.Fatalf("spill should replace the artifact: %+v", out[0].Result.Artifacts)
	}
	if len(resultText(out[0].Result)) >= len(big) {
		t.Fatal("preview was not shortened")
	}
	files, err := filepath.Glob(filepath.Join(dir, "data", "tool-output", "*", "*.txt"))
	if err != nil || len(files) != 1 {
		t.Fatalf("spilled files = %v, %v", files, err)
	}
	saved, err := os.ReadFile(files[0])
	if err != nil || string(saved) != big {
		t.Fatalf("saved output = %d bytes, %v", len(saved), err)
	}
	if !strings.Contains(resultText(out[0].Result), "not shown") {
		t.Fatalf("preview missing marker: %q", resultText(out[0].Result))
	}
}

func TestToolsActivatedIsRecorded(t *testing.T) {
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/agent/tool_search", effects: tool.EffectRead,
		run: func(context.Context, tool.Call) (tool.Result, error) {
			return tool.Result{
				Content:   []core.Part{{Kind: core.PartText, Text: "found"}},
				Activated: []tool.ID{"mcp/github/search"},
			}, nil
		},
	})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	e := exec.New(exec.Deps{Emit: rec.emit, MaxOutputBytes: 0})
	e.Run(context.Background(), baseRequest(set, rec, policy.ModeAuto), ids("tool_search"))
	found := false
	for _, typ := range rec.types() {
		if typ == core.TypeToolsActivated {
			found = true
		}
	}
	if !found {
		t.Fatalf("events = %v", rec.types())
	}
}

func TestWavesSerializeConflictsAndParallelizeDistinctReads(t *testing.T) {
	var mu sync.Mutex
	active, maxActive := 0, 0
	sameKey := &toolFunc{
		id: "builtin/fs/edit", effects: tool.EffectWrite,
		access: []tool.Access{{Key: "fs:/a", Mode: tool.AccessWrite}},
		run: func(ctx context.Context, _ tool.Call) (tool.Result, error) {
			mu.Lock()
			active++
			if active > maxActive {
				maxActive = active
			}
			mu.Unlock()
			time.Sleep(10 * time.Millisecond)
			mu.Lock()
			active--
			mu.Unlock()
			return tool.TextResult("ok"), nil
		},
	}
	reg := tool.NewRegistry()
	_ = reg.Add(sameKey)
	set := tool.Resolve(reg, nil, nil)
	e := exec.New(exec.Deps{MaxParallel: 4})
	e.Run(context.Background(), baseRequest(set, &recorder{}, policy.ModeAuto), ids("edit", "edit"))
	if maxActive != 1 {
		t.Fatalf("conflicting writes ran %d at once", maxActive)
	}

	parallel := &toolFunc{
		id: "builtin/fs/read", effects: tool.EffectRead,
		run: func(ctx context.Context, _ tool.Call) (tool.Result, error) {
			mu.Lock()
			active++
			if active > maxActive {
				maxActive = active
			}
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			mu.Lock()
			active--
			mu.Unlock()
			return tool.TextResult("ok"), nil
		},
	}
	parallel.plan = func(json.RawMessage) (tool.Plan, error) {
		return tool.Plan{Effects: tool.EffectRead, Access: []tool.Access{{Key: "net", Mode: tool.AccessRead}}}, nil
	}
	reg2 := tool.NewRegistry()
	_ = reg2.Add(parallel)
	set2 := tool.Resolve(reg2, nil, nil)
	maxActive, active = 0, 0
	e2 := exec.New(exec.Deps{MaxParallel: 4})
	e2.Run(context.Background(), baseRequest(set2, &recorder{}, policy.ModeAsk), ids("read", "read", "read"))
	if maxActive < 2 {
		t.Fatalf("distinct reads never ran in parallel (max %d)", maxActive)
	}
}

type verifyFail struct{}

func (verifyFail) Before(context.Context, core.SessionID, core.TurnID, tool.Call, tool.Plan, tool.Env) error {
	return nil
}
func (verifyFail) After(context.Context, tool.Call, tool.Plan) error { return nil }
func (verifyFail) Verify(context.Context, tool.Call, tool.Plan, tool.Env) error {
	return errors.New("the file changed")
}

func TestTOCTOUPreventsRun(t *testing.T) {
	ran := false
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{
		id: "builtin/fs/edit", effects: tool.EffectWrite,
		run: func(context.Context, tool.Call) (tool.Result, error) { ran = true; return tool.TextResult(""), nil },
	})
	set := tool.Resolve(reg, nil, nil)
	e := exec.New(exec.Deps{Changes: verifyFail{}})
	out := e.Run(context.Background(), baseRequest(set, &recorder{}, policy.ModeAuto), ids("edit"))
	if ran {
		t.Fatal("edit ran after the premise changed")
	}
	if !out[0].Result.IsError {
		t.Fatalf("outcome = %+v", out[0])
	}
}

func TestMissingToolIsAModelVisibleError(t *testing.T) {
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{id: "builtin/fs/read", effects: tool.EffectRead, run: func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult(""), nil }})
	set := tool.Resolve(reg, nil, nil)
	out := exec.New(exec.Deps{}).Run(context.Background(), baseRequest(set, &recorder{}, policy.ModeAsk), ids("gone"))
	if !out[0].Result.IsError || !strings.Contains(resultText(out[0].Result), "not available") {
		t.Fatalf("outcome = %+v", out[0])
	}
}

func resultText(r tool.Result) string {
	var b strings.Builder
	for _, p := range r.Content {
		b.WriteString(p.Text)
	}
	return b.String()
}

func toStrings(types []core.SessionEventType) []string {
	out := make([]string, len(types))
	for i, t := range types {
		out[i] = string(t)
	}
	return out
}

func TestPostToolUseFailureEvent(t *testing.T) {
	var seen hook.Event
	hooks := hook.NewSet(hook.Options{TrustedWorkspace: true})
	_ = hooks.Add(hook.Func{
		HookID: "notify-failure", HookSource: hook.SourceUser,
		HookEvents: []hook.Event{hook.PostToolUseFailure},
		Fn: func(_ context.Context, in hook.Input) (hook.Output, error) {
			seen = in.Event
			if !in.IsError {
				t.Error("failure hook saw IsError=false")
			}
			return hook.Output{Context: "failure noted"}, nil
		},
	})
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{id: "builtin/test/fail", effects: tool.EffectRead, run: func(context.Context, tool.Call) (tool.Result, error) {
		return tool.ErrorResult("boom"), nil
	}})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	executor := exec.New(exec.Deps{Emit: rec.emit, Hooks: hooks})
	req := baseRequest(set, rec, policy.ModeAuto)
	out := executor.Run(context.Background(), req, ids("fail"))
	if seen != hook.PostToolUseFailure {
		t.Fatalf("hook event = %q", seen)
	}
	if len(out) != 1 || !strings.Contains(resultTextOf(out[0]), "failure noted") {
		t.Fatalf("result = %+v", out)
	}
}

func resultTextOf(out exec.Outcome) string {
	var b strings.Builder
	for _, p := range out.Result.Content {
		b.WriteString(p.Text)
	}
	return b.String()
}

func TestPermissionRequestHookCanAllowWithoutAsking(t *testing.T) {
	hooks := hook.NewSet(hook.Options{TrustedWorkspace: true})
	_ = hooks.Add(hook.Func{
		HookID: "allow-write", HookSource: hook.SourceUser,
		HookEvents: []hook.Event{hook.PermissionRequest},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Decision: hook.DecisionAllow}, nil
		},
	})
	ran := false
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{id: "builtin/test/write", effects: tool.EffectWrite, run: func(context.Context, tool.Call) (tool.Result, error) {
		ran = true
		return tool.TextResult("ok"), nil
	}})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	interactor := &fakeInteractor{}
	executor := exec.New(exec.Deps{Emit: rec.emit, Hooks: hooks, Interactor: interactor})
	out := executor.Run(context.Background(), baseRequest(set, rec, policy.ModeAsk), ids("write"))
	if !ran || out[0].Status != "ok" {
		t.Fatalf("ran=%t outcome=%+v", ran, out)
	}
	if len(interactor.requests) != 0 {
		t.Fatalf("approval was requested despite hook allow: %d", len(interactor.requests))
	}
}

func TestPermissionRequestHookCanDeny(t *testing.T) {
	hooks := hook.NewSet(hook.Options{TrustedWorkspace: true})
	_ = hooks.Add(hook.Func{
		HookID: "deny-write", HookSource: hook.SourceUser,
		HookEvents: []hook.Event{hook.PermissionRequest},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Decision: hook.DecisionDeny, Reason: "policy says no"}, nil
		},
	})
	ran := false
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{id: "builtin/test/write", effects: tool.EffectWrite, run: func(context.Context, tool.Call) (tool.Result, error) {
		ran = true
		return tool.TextResult("ok"), nil
	}})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	executor := exec.New(exec.Deps{Emit: rec.emit, Hooks: hooks, Interactor: &fakeInteractor{}})
	out := executor.Run(context.Background(), baseRequest(set, rec, policy.ModeAsk), ids("write"))
	if ran || out[0].Status != "denied" {
		t.Fatalf("ran=%t outcome=%+v", ran, out)
	}
	if !strings.Contains(out[0].Result.Content[0].Text, "policy says no") {
		t.Fatalf("deny reason lost: %q", out[0].Result.Content[0].Text)
	}
}

func TestApprovalReportsPhases(t *testing.T) {
	reg := tool.NewRegistry()
	_ = reg.Add(&toolFunc{id: "builtin/test/write", effects: tool.EffectWrite, run: func(context.Context, tool.Call) (tool.Result, error) {
		return tool.TextResult("ok"), nil
	}})
	set := tool.Resolve(reg, nil, nil)
	rec := &recorder{}
	interactor := &fakeInteractor{respond: func(in core.Interaction) core.Response {
		var req core.ApprovalRequest
		_ = json.Unmarshal(in.Payload, &req)
		decisions := make([]core.ApprovalDecision, 0, len(req.Items))
		for _, item := range req.Items {
			decisions = append(decisions, core.ApprovalDecision{Call: item.Call, Allow: true})
		}
		data, _ := json.Marshal(core.ApprovalResponse{Decisions: decisions})
		return core.Response{Answered: true, Data: data}
	}}
	executor := exec.New(exec.Deps{Emit: rec.emit, Interactor: interactor})
	var phases []string
	req := baseRequest(set, rec, policy.ModeAsk)
	req.OnPhase = func(name string) { phases = append(phases, name) }
	out := executor.Run(context.Background(), req, ids("write"))
	if len(out) != 1 || out[0].Status != "ok" {
		t.Fatalf("outcome = %+v", out)
	}
	want := []string{"awaiting_permission", "executing_tools"}
	if strings.Join(phases, ",") != strings.Join(want, ",") {
		t.Fatalf("phases = %v", phases)
	}
}
