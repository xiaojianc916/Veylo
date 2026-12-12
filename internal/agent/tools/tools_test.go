package tools_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"veylo/internal/agent/policy/shellparse"
	"veylo/internal/agent/tool"
	"veylo/internal/agent/tools"
)

func setup(t *testing.T) (tool.Env, map[string]tool.Tool) {
	t.Helper()
	root := t.TempDir()
	byName := map[string]tool.Tool{}
	for _, tl := range tools.BuiltinsWith(tools.Options{AllowPrivateHosts: true}) {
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
	res, err := run(t, byName["write"], env, map[string]any{"file_path": "dir/a.txt", "content": "hello\nworld\n"})
	if err != nil || res.IsError {
		t.Fatalf("write = %+v, %v", res, err)
	}
	res, err = run(t, byName["read"], env, map[string]any{"file_path": "dir/a.txt"})
	if err != nil || res.IsError {
		t.Fatalf("read = %+v, %v", res, err)
	}
	text := res.Content[0].Text
	if !strings.Contains(text, "hello") || !strings.Contains(text, "1\t") {
		t.Fatalf("read text = %q", text)
	}

	res, err = run(t, byName["edit"], env, map[string]any{"file_path": "dir/a.txt", "old_string": "world", "new_string": "there"})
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
	_, _ = run(t, byName["write"], env, map[string]any{"file_path": "a.txt", "content": "x x"})
	res, _ := run(t, byName["edit"], env, map[string]any{"file_path": "a.txt", "old_string": "x", "new_string": "y"})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "2 occurrences") {
		t.Fatalf("ambiguous edit = %+v", res)
	}
	res, _ = run(t, byName["edit"], env, map[string]any{"file_path": "a.txt", "old_string": "zzz", "new_string": "y"})
	if !res.IsError {
		t.Fatalf("missing edit = %+v", res)
	}
}

func TestWritePlanDeclaresTrackingAndAccess(t *testing.T) {
	env, byName := setup(t)
	raw := json.RawMessage(`{"file_path":"a.txt","content":"x"}`)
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
	_, _ = run(t, byName["write"], env, map[string]any{"file_path": "src/a.go", "content": "package a\nfunc needle() {}\n"})
	_, _ = run(t, byName["write"], env, map[string]any{"file_path": "src/b.txt", "content": "needle in text\n"})

	res, err := run(t, byName["glob"], env, map[string]any{"pattern": "src/**/*.go"})
	if err != nil || res.IsError {
		t.Fatalf("glob = %+v, %v", res, err)
	}
	if !strings.Contains(res.Content[0].Text, "src/a.go") || strings.Contains(res.Content[0].Text, "b.txt") {
		t.Fatalf("glob text = %q", res.Content[0].Text)
	}

	res, err = run(t, byName["grep"], env, map[string]any{"pattern": "needle", "file_path": "src", "glob": "*.go", "output_mode": "content"})
	if err != nil || res.IsError {
		t.Fatalf("grep = %+v, %v", res, err)
	}
	if !strings.Contains(res.Content[0].Text, "a.go:2") {
		t.Fatalf("grep text = %q", res.Content[0].Text)
	}
}

type fakePS struct {
	tree shellparse.PowerShellTree
	err  error
}

func (f fakePS) ParsePowerShell(context.Context, string) (shellparse.PowerShellTree, error) {
	return f.tree, f.err
}

// TestShellPlanUsesPowerShellAST checks plan 5.11's wiring: the shell tool
// asks the injected parser, and a literal pipeline yields one target per
// command with the read-only flags from the analyzer.
func TestShellPlanUsesPowerShellAST(t *testing.T) {
	reg := tool.NewRegistry()
	err := tools.RegisterWith(reg, tools.Options{PowerShell: fakePS{tree: shellparse.PowerShellTree{
		Commands: []shellparse.PowerShellCommand{
			{Argv: []string{"Get-ChildItem", "-Recurse"}},
			{Argv: []string{"Remove-Item", "x"}},
			{Argv: []string{"Get-Content", "a"}, Writes: []string{"out.txt"}},
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	shell, ok := reg.Get(tool.ID("builtin/tools/shell"))
	if !ok {
		t.Fatal("shell tool missing")
	}
	plan, err := shell.Plan(context.Background(), tool.Env{}, json.RawMessage(`{"command":"x","dialect":"powershell"}`))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Targets) != 4 { // three commands plus one write target
		t.Fatalf("targets = %+v", plan.Targets)
	}
	if !plan.Targets[0].ReadOnly || plan.Targets[1].ReadOnly || !plan.Targets[2].ReadOnly {
		t.Fatalf("read-only flags = %+v", plan.Targets)
	}
	if plan.Targets[3].Kind != tool.TargetPath || plan.Targets[3].Value != "out.txt" {
		t.Fatalf("write target = %+v", plan.Targets[3])
	}
	if len(plan.Tracking.Paths) != 1 || plan.Tracking.Paths[0] != "out.txt" {
		t.Fatalf("tracking = %+v", plan.Tracking)
	}
}

// TestShellPlanFallsBackWhenParserFails checks a broken helper degrades to the
// conservative tokenizer instead of failing the plan.
func TestShellPlanFallsBackWhenParserFails(t *testing.T) {
	reg := tool.NewRegistry()
	err := tools.RegisterWith(reg, tools.Options{PowerShell: fakePS{err: context.DeadlineExceeded}})
	if err != nil {
		t.Fatal(err)
	}
	shell, _ := reg.Get(tool.ID("builtin/tools/shell"))
	plan, err := shell.Plan(context.Background(), tool.Env{}, json.RawMessage(`{"command":"Remove-Item x","dialect":"powershell"}`))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Targets) != 1 || plan.Targets[0].ReadOnly {
		t.Fatalf("fallback targets = %+v", plan.Targets)
	}
}

// TestShellPlanWithRealPowerShellHelper checks the production wiring end to
// end: the built-in shell tool asks the resident helper and gets the AST
// pipeline, not the fallback's Dynamic verdict.
func TestShellPlanWithRealPowerShellHelper(t *testing.T) {
	if _, err := exec.LookPath("pwsh"); err != nil {
		t.Skip("pwsh is not installed")
	}
	helper := shellparse.NewPowerShellHelper()
	defer helper.Close()
	reg := tool.NewRegistry()
	if err := tools.RegisterWith(reg, tools.Options{PowerShell: helper}); err != nil {
		t.Fatal(err)
	}
	shell, _ := reg.Get(tool.ID("builtin/tools/shell"))
	plan, err := shell.Plan(context.Background(), tool.Env{},
		json.RawMessage(`{"command":"Get-ChildItem | Remove-Item x","dialect":"powershell"}`))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Targets) != 2 {
		t.Fatalf("targets = %+v", plan.Targets)
	}
	if !plan.Targets[0].ReadOnly || plan.Targets[0].Dynamic || plan.Targets[1].ReadOnly {
		t.Fatalf("targets = %+v", plan.Targets)
	}
}
