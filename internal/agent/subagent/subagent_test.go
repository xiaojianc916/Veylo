package subagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"poietica/internal/agent/tasks"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

type fakeRunner struct {
	result RunResult
	err    error
}

func (f fakeRunner) Run(ctx context.Context, req RunRequest) (RunResult, error) {
	if req.Report != nil {
		req.Report(Message{Role: "assistant", Text: "working"})
	}
	return f.result, f.err
}

func TestPolicyFiltersRecursionAndWrites(t *testing.T) {
	explore := NewPolicy(BuiltinExplore())
	read := tools.Tool{Name: "read_file", ReadOnly: true, Permission: "read"}
	write := tools.Tool{Name: "write_file", Permission: "edit"}
	agent := tools.Tool{Name: "agent_task", ReadOnly: true, Permission: "task"}
	if !explore.Allows(read) {
		t.Fatal("read should be allowed")
	}
	if explore.Allows(write) || explore.Allows(agent) {
		t.Fatal("write/recursion should be denied")
	}
	gp := NewPolicy(BuiltinGeneralPurpose())
	if !gp.Allows(write) {
		t.Fatal("general-purpose should allow writes")
	}
	if gp.Allows(agent) {
		t.Fatal("recursion must be denied")
	}
	if got := PermissionMode(domain.ApprovalGuarded, Definition{PermissionMode: "yolo"}); got != domain.ApprovalGuarded {
		t.Fatalf("child widened parent posture: %s", got)
	}
}

func TestManagerLifecycleAndNotification(t *testing.T) {
	reg := tasks.NewRegistry()
	m := NewManager(fakeRunner{result: RunResult{Text: "done", Usage: domain.Usage{Input: 10, Output: 5}, ToolUses: 2}}, reg)
	info, err := m.Start(context.Background(), RunRequest{
		ParentThreadID: "p", AgentType: "Explore", Prompt: "find it", Workspace: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if info.Status != Running {
		t.Fatalf("info = %+v", info)
	}
	waited, err := m.Wait(context.Background(), info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if waited.Status != Completed || waited.ToolUses != 2 {
		t.Fatalf("waited = %+v", waited)
	}
	transcript, ok := m.Get(info.ID)
	if !ok || len(transcript.Messages) != 1 {
		t.Fatalf("transcript = %+v", transcript)
	}
	list := reg.List("p")
	if len(list) != 1 || list[0].Status != tasks.Completed {
		t.Fatalf("tasks = %+v", list)
	}
}

func TestManagerFailureAndStop(t *testing.T) {
	m := NewManager(fakeRunner{err: errors.New("boom")}, nil)
	info, err := m.Start(context.Background(), RunRequest{ParentThreadID: "p", Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	waited, _ := m.Wait(context.Background(), info.ID)
	if waited.Status != Failed || waited.Error != "boom" {
		t.Fatalf("waited = %+v", waited)
	}
	if m.Stop(info.ID, "user") {
		t.Fatal("terminal child should not stop")
	}
	_ = time.Now()
}

func TestSteeringQueue(t *testing.T) {
	block := make(chan struct{})
	runner := runnerFunc(func(ctx context.Context, req RunRequest) (RunResult, error) {
		<-block
		return RunResult{Text: "ok"}, nil
	})
	m := NewManager(runner, nil)
	info, err := m.Start(context.Background(), RunRequest{Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if !m.Steer(info.ID, "also this") {
		t.Fatal("steer should queue")
	}
	if got := m.DrainSteering(info.ID); len(got) != 1 || got[0] != "also this" {
		t.Fatalf("drained = %v", got)
	}
	close(block)
	_, _ = m.Wait(context.Background(), info.ID)
}

type runnerFunc func(context.Context, RunRequest) (RunResult, error)

func (f runnerFunc) Run(ctx context.Context, req RunRequest) (RunResult, error) { return f(ctx, req) }
