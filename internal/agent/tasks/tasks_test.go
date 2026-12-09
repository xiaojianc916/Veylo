package tasks_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/tasks"
)

func TestRegistryLifecycle(t *testing.T) {
	dir := t.TempDir()
	reg := tasks.New(dir)
	task := reg.Create(tasks.KindShell, "run tests", "s1", "c1")
	if task.Status != tasks.StatusRunning || task.Output == "" {
		t.Fatalf("task = %+v", task)
	}
	if err := os.WriteFile(task.Output, []byte("first\nsecond\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, got, err := reg.Output(task.ID, 64)
	if err != nil || !strings.Contains(text, "second") || got.Status != tasks.StatusRunning {
		t.Fatalf("output = %q task=%+v err=%v", text, got, err)
	}
	stopped := false
	reg.Attach(task.ID, func() bool { stopped = true; return true })
	if !reg.Stop(task.ID) || !stopped {
		t.Fatal("stop did not reach the attached function")
	}
	final, ok := reg.Get(task.ID)
	if !ok || final.Status != tasks.StatusCancelled || final.EndedAt.IsZero() {
		t.Fatalf("stopped task = %+v", final)
	}
	// A late wait-goroutine result must not overwrite the user's cancellation.
	reg.Finish(task.ID, tasks.StatusFailed, 1, os.ErrDeadlineExceeded)
	final, _ = reg.Get(task.ID)
	if final.Status != tasks.StatusCancelled {
		t.Fatalf("terminal status overwritten: %+v", final)
	}

	done := reg.Create(tasks.KindAgent, "done", "s1", "")
	reg.Finish(done.ID, tasks.StatusCompleted, 0, nil)
	reg.Finish(done.ID, tasks.StatusFailed, 1, os.ErrDeadlineExceeded)
	if task, _ := reg.Get(done.ID); task.Status != tasks.StatusCompleted {
		t.Fatalf("completion overwritten: %+v", task)
	}
}

func TestRegistryListAndStopAll(t *testing.T) {
	reg := tasks.New(t.TempDir())
	first := reg.Create(tasks.KindShell, "one", core.SessionID("s1"), "")
	second := reg.Create(tasks.KindAgent, "two", core.SessionID("s2"), "")
	reg.Attach(second.ID, func() bool { return true })
	if got := reg.List("s1"); len(got) != 1 || got[0].ID != first.ID {
		t.Fatalf("list s1 = %+v", got)
	}
	if got := reg.List(""); len(got) != 2 {
		t.Fatalf("list all = %+v", got)
	}
	if stopped := reg.StopAll("s2"); stopped != 1 {
		t.Fatalf("stopAll = %d", stopped)
	}
	if task, _ := reg.Get(second.ID); !task.Done() {
		t.Fatalf("second still running: %+v", task)
	}
}

func TestOutputTruncation(t *testing.T) {
	dir := t.TempDir()
	reg := tasks.New(dir)
	task := reg.Create(tasks.KindShell, "long", "", "")
	if err := os.MkdirAll(filepath.Dir(task.Output), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(task.Output, []byte(strings.Repeat("x", 100)), 0o644); err != nil {
		t.Fatal(err)
	}
	text, _, err := reg.Output(task.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "output truncated") || len(text) > 100 {
		t.Fatalf("text = %q", text)
	}
}

func TestFormatNotification(t *testing.T) {
	task := tasks.Task{
		ID: "t1", Kind: tasks.KindShell, Status: tasks.StatusFailed,
		Title: "build", Output: "/tmp/t1.log", Error: "exit 1",
	}
	got := tasks.FormatNotification(task, "build failed")
	for _, want := range []string{"<task-notification>", "task-id: t1", "status: failed", "output-file: /tmp/t1.log", "build failed"} {
		if !strings.Contains(got, want) {
			t.Fatalf("notification missing %q:\n%s", want, got)
		}
	}
}
