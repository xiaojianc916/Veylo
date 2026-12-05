package tools_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"poietica/internal/agent/tool"
	"poietica/internal/agent/tools"
)

func setup(t *testing.T) (tool.Env, map[string]tool.Tool) {
	t.Helper()
	root := t.TempDir()
	byName := map[string]tool.Tool{}
	for _, tl := range tools.Builtins() {
		byName[tool.ModelName(tl.Spec().ID)] = tl
	}
	return tool.Env{WorkspaceRoot: root}, byName
}

func run(t *testing.T, tl tool.Tool, env tool.Env, args any) (tool.Result, error) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := tl.Plan(context.Background(), env, raw)
	if err != nil {
		return tool.Result{}, err
	}
	call := tool.Call{ID: "c", Name: "x", Args: raw}
	return tl.Run(context.Background(), env, call, plan)
}

func TestWriteReadEdit(t *testing.T) {
	env, byName := setup(t)
	res, err := run(t, byName["write"], env, map[string]any{"path": "dir/a.txt", "content": "hello\nworld\n"})
	if err != nil || res.IsError {
		t.Fatalf("write = %+v, %v", res, err)
	}
	res, err = run(t, byName["read"], env, map[string]any{"path": "dir/a.txt"})
	if err != nil || res.IsError {
		t.Fatalf("read = %+v, %v", res, err)
	}
	text := res.Content[0].Text
	if !strings.Contains(text, "hello") || !strings.Contains(text, "1\t") {
		t.Fatalf("read text = %q", text)
	}

	res, err = run(t, byName["edit"], env, map[string]any{"path": "dir/a.txt", "oldText": "world", "newText": "there"})
	if err != nil || res.IsError {
		t.Fatalf("edit = %+v, %v", res, err)
	}
	data, _ := os.ReadFile(filepath.Join(env.WorkspaceRoot, "dir", "a.txt"))
	if string(data) != "hello\nthere\n" {
		t.Fatalf("content = %q", data)
	}
}

func TestEditRequiresUniqueMatch(t *testing.T) {
	env, byName := setup(t)
	_, _ = run(t, byName["write"], env, map[string]any{"path": "a.txt", "content": "x x"})
	res, _ := run(t, byName["edit"], env, map[string]any{"path": "a.txt", "oldText": "x", "newText": "y"})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "2 times") {
		t.Fatalf("ambiguous edit = %+v", res)
	}
	res, _ = run(t, byName["edit"], env, map[string]any{"path": "a.txt", "oldText": "zzz", "newText": "y"})
	if !res.IsError {
		t.Fatalf("missing edit = %+v", res)
	}
}

func TestWritePlanDeclaresTrackingAndAccess(t *testing.T) {
	env, byName := setup(t)
	raw := json.RawMessage(`{"path":"a.txt","content":"x"}`)
	plan, err := byName["write"].Plan(context.Background(), env, raw)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.Tracking.Level != tool.TrackingExact || len(plan.Tracking.Paths) != 1 {
		t.Fatalf("tracking = %+v", plan.Tracking)
	}
	if len(plan.Access) != 1 || plan.Access[0].Mode != tool.AccessWrite {
		t.Fatalf("access = %+v", plan.Access)
	}
	if !plan.Effects.Has(tool.EffectWrite) {
		t.Fatalf("effects = %s", plan.Effects)
	}
}

func TestShellEcho(t *testing.T) {
	env, byName := setup(t)
	script := "echo hello-shell"
	dialect := "posix"
	if runtime.GOOS == "windows" {
		script = "Write-Output hello-shell"
		dialect = "powershell"
	}
	res, err := run(t, byName["shell"], env, map[string]any{"command": script, "dialect": dialect})
	if err != nil {
		t.Fatalf("shell: %v", err)
	}
	if res.IsError || !strings.Contains(res.Content[0].Text, "hello-shell") {
		t.Fatalf("shell result = %+v", res)
	}
}

func TestShellPlanUsesStructuredTargets(t *testing.T) {
	env, byName := setup(t)
	raw := json.RawMessage(`{"command":"git status && rm -rf build","dialect":"posix"}`)
	plan, err := byName["shell"].Plan(context.Background(), env, raw)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	commands := 0
	for _, target := range plan.Targets {
		if target.Kind == tool.TargetCommand {
			commands++
		}
	}
	if commands != 2 {
		t.Fatalf("targets = %+v", plan.Targets)
	}
	if !plan.Effects.Has(tool.EffectExec) {
		t.Fatalf("effects = %s", plan.Effects)
	}
	for _, a := range plan.Access {
		if !a.Exclusive {
			t.Fatal("shell access is not exclusive")
		}
	}
}

func TestGlobAndGrep(t *testing.T) {
	env, byName := setup(t)
	_, _ = run(t, byName["write"], env, map[string]any{"path": "src/a.go", "content": "package a\nfunc needle() {}\n"})
	_, _ = run(t, byName["write"], env, map[string]any{"path": "src/b.txt", "content": "needle in text\n"})

	res, err := run(t, byName["glob"], env, map[string]any{"pattern": "src/**/*.go"})
	if err != nil || res.IsError {
		t.Fatalf("glob = %+v, %v", res, err)
	}
	if !strings.Contains(res.Content[0].Text, "src/a.go") || strings.Contains(res.Content[0].Text, "b.txt") {
		t.Fatalf("glob text = %q", res.Content[0].Text)
	}

	res, err = run(t, byName["grep"], env, map[string]any{"pattern": "needle", "path": "src", "glob": "*.go"})
	if err != nil || res.IsError {
		t.Fatalf("grep = %+v, %v", res, err)
	}
	if !strings.Contains(res.Content[0].Text, "a.go:2") {
		t.Fatalf("grep text = %q", res.Content[0].Text)
	}
}
