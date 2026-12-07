package hook_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/hook"
)

func TestCommandHookReadsJSONResponse(t *testing.T) {
	var got []byte
	var argv []string
	run := func(_ context.Context, args []string, stdin []byte, _ time.Duration) ([]byte, int, error) {
		argv = args
		got = stdin
		return []byte(`{"decision":"deny","reason":"no writes","context":"be careful"}`), 0, nil
	}
	h, err := hook.NewCommandHook("user.lint", hook.SourceUser, hook.CommandSpec{
		Events: []string{"PreToolUse"}, Command: []string{"lint", "--json"},
	}, run)
	if err != nil {
		t.Fatalf("NewCommandHook: %v", err)
	}
	out, err := h.Invoke(context.Background(), hook.Input{
		Event: hook.PreToolUse, Session: core.SessionID("s"), Turn: core.TurnID("t"),
		Tool: "edit", Args: json.RawMessage(`{"path":"a"}`),
	})
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if out.Decision != hook.DecisionDeny || out.Reason != "no writes" || out.Context != "be careful" {
		t.Fatalf("output = %+v", out)
	}
	if len(argv) != 2 || argv[0] != "lint" {
		t.Fatalf("argv = %v", argv)
	}
	var in struct {
		Event string `json:"event"`
		Tool  string `json:"tool"`
		Args  struct {
			Path string `json:"path"`
		} `json:"args"`
	}
	if err := json.Unmarshal(got, &in); err != nil {
		t.Fatalf("stdin: %v", err)
	}
	if in.Event != "PreToolUse" || in.Tool != "edit" || in.Args.Path != "a" {
		t.Fatalf("stdin = %s", got)
	}
}

func TestCommandHookFailureAndBlock(t *testing.T) {
	fail := func(context.Context, []string, []byte, time.Duration) ([]byte, int, error) {
		return nil, 0, errors.New("boom")
	}
	set := hook.NewSet(hook.Options{Timeout: time.Second})
	h, err := hook.NewCommandHook("user.strict", hook.SourceUser, hook.CommandSpec{
		Events: []string{"PreToolUse"}, Command: []string{"check"}, FailureBlock: true,
	}, fail)
	if err != nil {
		t.Fatal(err)
	}
	if err := set.Add(h); err != nil {
		t.Fatal(err)
	}
	res := set.Run(context.Background(), hook.PreToolUse, hook.Input{Tool: "shell"})
	if res.Decision != hook.DecisionDeny {
		t.Fatalf("decision = %v, want deny for a blocking hook failure", res.Decision)
	}

	// A workspace hook may not block, whatever its spec says.
	ws, err := hook.NewCommandHook("workspace.strict", hook.SourceWorkspace, hook.CommandSpec{
		Events: []string{"PreToolUse"}, Command: []string{"check"}, FailureBlock: true,
	}, fail)
	if err != nil {
		t.Fatal(err)
	}
	if ws.FailureBlock() {
		t.Fatal("workspace hook was allowed to block on failure")
	}
}
