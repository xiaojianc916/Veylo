package hooks

import (
	"context"
	"errors"
	"testing"
)

func TestRunnerChainsContextAndDenies(t *testing.T) {
	r := NewRunner()
	r.Add(FuncHook{On: PreToolUse, Fn: func(context.Context, Input) (Result, error) {
		return Result{AdditionalContext: "note one", ModifiedInput: `{"path":"b.txt"}`}, nil
	}})
	r.Add(FuncHook{On: PreToolUse, Fn: func(context.Context, Input) (Result, error) {
		return Result{Decision: DecisionDeny, Reason: "blocked"}, nil
	}})
	res := r.Run(context.Background(), Input{Event: PreToolUse, ToolName: "write_file"})
	if res.Decision != DecisionDeny || res.Reason != "blocked" {
		t.Fatalf("res = %+v", res)
	}
	if res.AdditionalContext != "note one" || res.ModifiedInput != `{"path":"b.txt"}` {
		t.Fatalf("res = %+v", res)
	}
}

func TestRunnerFailsClosedOnPreToolError(t *testing.T) {
	r := NewRunner()
	r.Add(FuncHook{On: PreToolUse, Fn: func(context.Context, Input) (Result, error) {
		return Result{}, errors.New("boom")
	}})
	if res := r.Run(context.Background(), Input{Event: PreToolUse}); res.Decision != DecisionDeny {
		t.Fatalf("res = %+v", res)
	}
	r2 := NewRunner()
	r2.Add(FuncHook{On: PostToolUse, Fn: func(context.Context, Input) (Result, error) {
		return Result{}, errors.New("boom")
	}})
	if res := r2.Run(context.Background(), Input{Event: PostToolUse}); res.Decision != DecisionNone {
		t.Fatalf("post hook should not deny: %+v", res)
	}
}

func TestTrustManager(t *testing.T) {
	m := NewTrustManager(nil)
	if ok, _ := m.Evaluate("hook.js", "h1"); ok {
		t.Fatal("untrusted hook should not run")
	}
	if err := m.Trust("hook.js", "h1", "workspace"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := m.Evaluate("hook.js", "h1"); !ok {
		t.Fatal("trusted hook should run")
	}
	if ok, reason := m.Evaluate("hook.js", "h2"); ok {
		t.Fatalf("changed hook should require re-trust: %s", reason)
	}
	if ok, _ := m.Evaluate("", ""); !ok {
		t.Fatal("built-in hooks should run")
	}
}
