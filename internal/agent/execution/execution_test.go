package execution

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poietica/internal/agent/hooks"
	"poietica/internal/agent/permission"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

func testRegistry() *tools.Registry {
	return tools.NewRegistry(
		tools.Tool{
			Name: "read_file", ReadOnly: true, SideEffect: "none", Permission: "read", Risk: "low",
			Parameters: tools.ParamSchema(map[string]any{"path": tools.Prop("string", "path")}, "path"),
			Run: func(_ context.Context, args json.RawMessage, _ tools.Env) (string, error) {
				var in struct {
					Path string `json:"path"`
				}
				_ = json.Unmarshal(args, &in)
				data, err := os.ReadFile(in.Path)
				return string(data), err
			},
		},
		tools.Tool{
			Name: "write_file", SideEffect: "workspace", Permission: "edit", Risk: "medium",
			RequiresRead: true,
			Parameters:   tools.ParamSchema(map[string]any{"path": tools.Prop("string", "path"), "content": tools.Prop("string", "content")}, "path", "content"),
			Run: func(_ context.Context, args json.RawMessage, _ tools.Env) (string, error) {
				var in struct{ Path, Content string }
				_ = json.Unmarshal(args, &in)
				return "wrote", os.WriteFile(in.Path, []byte(in.Content), 0o644)
			},
		},
	)
}

func TestExecutorAsksAndExecutes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	broker := permission.FuncBroker{RequestFn: func(_ context.Context, req permission.Request) (permission.Resolution, error) {
		if req.ToolName != "write_file" {
			t.Fatalf("tool = %s", req.ToolName)
		}
		return permission.Resolution{Decision: permission.Allow}, nil
	}}
	exec := New(testRegistry(), permission.New(permission.Config{}), broker, hooks.NewRunner(), Config{
		ArtifactsDir: filepath.Join(dir, "artifacts"), Project: dir,
	})
	res := exec.Execute(context.Background(), Request{
		SessionID: "s", CallID: "c1", ToolName: "write_file",
		Arguments: `{"path":"` + strings.ReplaceAll(path, `\`, `\\`) + `","content":"hi"}`,
		Workspace: dir, Mode: string(domain.ApprovalBuild),
	})
	if !res.Success || res.Error != "" {
		t.Fatalf("res = %+v", res)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "hi" {
		t.Fatalf("file = %q, %v", data, err)
	}
}

func TestExecutorDeniesWhenBrokerSaysNo(t *testing.T) {
	dir := t.TempDir()
	broker := permission.FuncBroker{RequestFn: func(context.Context, permission.Request) (permission.Resolution, error) {
		return permission.Resolution{Decision: permission.Deny}, nil
	}}
	exec := New(testRegistry(), permission.New(permission.Config{}), broker, hooks.NewRunner(), Config{})
	res := exec.Execute(context.Background(), Request{
		SessionID: "s", CallID: "c1", ToolName: "write_file",
		Arguments: `{"path":"x.txt","content":"hi"}`, Workspace: dir, Mode: string(domain.ApprovalBuild),
	})
	if !res.Denied || res.Success {
		t.Fatalf("res = %+v", res)
	}
}

func TestExecutorHookCanDeny(t *testing.T) {
	r := hooks.NewRunner()
	r.Add(hooks.FuncHook{On: hooks.PreToolUse, Fn: func(context.Context, hooks.Input) (hooks.Result, error) {
		return hooks.Result{Decision: hooks.DecisionDeny, Reason: "no"}, nil
	}})
	exec := New(testRegistry(), permission.New(permission.Config{}), permission.DenyAll{}, r, Config{})
	res := exec.Execute(context.Background(), Request{SessionID: "s", CallID: "c", ToolName: "read_file", Arguments: `{"path":"a"}`, Workspace: t.TempDir(), Mode: "yolo"})
	if !res.Denied || !strings.Contains(res.Error, "hook") {
		t.Fatalf("res = %+v", res)
	}
}

func TestExecutorSettlesOversizedOutput(t *testing.T) {
	reg := tools.NewRegistry(tools.Tool{
		Name: "big", ReadOnly: true, SideEffect: "none", Permission: "read", Risk: "low", MaxOutput: 100,
		Run: func(context.Context, json.RawMessage, tools.Env) (string, error) {
			return strings.Repeat("x", 5000), nil
		},
	})
	dir := t.TempDir()
	exec := New(reg, permission.New(permission.Config{}), permission.DenyAll{}, nil, Config{ArtifactsDir: dir})
	res := exec.Execute(context.Background(), Request{SessionID: "s", CallID: "c1", ToolName: "big", Arguments: `{}`, Workspace: dir, Mode: "yolo"})
	if !res.Success || !res.Truncated || res.ArtifactPath == "" {
		t.Fatalf("res = %+v", res)
	}
	if _, err := os.Stat(res.ArtifactPath); err != nil {
		t.Fatal(err)
	}
}

func TestExecuteScheduleGroupsAndFillsSkipped(t *testing.T) {
	reg := tools.NewRegistry(
		tools.Tool{Name: "read_a", ReadOnly: true, SideEffect: "none", Permission: "read", Risk: "low",
			Run: func(context.Context, json.RawMessage, tools.Env) (string, error) { return "a", nil }},
		tools.Tool{Name: "read_b", ReadOnly: true, SideEffect: "none", Permission: "read", Risk: "low",
			Run: func(context.Context, json.RawMessage, tools.Env) (string, error) { return "b", nil }},
		tools.Tool{Name: "write_c", SideEffect: "workspace", Permission: "edit", Risk: "medium",
			Run: func(context.Context, json.RawMessage, tools.Env) (string, error) { return "c", nil }},
	)
	exec := New(reg, permission.New(permission.Config{AllowedTools: map[string]bool{"write_c": true}}), permission.DenyAll{}, nil, Config{})
	reqs := []Request{
		{CallID: "1", ToolName: "read_a", Arguments: `{}`, Mode: "yolo"},
		{CallID: "2", ToolName: "read_b", Arguments: `{}`, Mode: "yolo"},
		{CallID: "3", ToolName: "write_c", Arguments: `{}`, Mode: "yolo"},
	}
	schedule := exec.Schedule(reqs)
	if len(schedule.ParallelGroups) != 2 {
		t.Fatalf("groups = %v", schedule.ParallelGroups)
	}
	results := exec.ExecuteSchedule(context.Background(), reqs, schedule)
	if len(results) != 3 {
		t.Fatalf("results = %d", len(results))
	}
	for i, r := range results {
		if !r.Success {
			t.Fatalf("result %d = %+v", i, r)
		}
	}
}
