package tasks

import (
	"strings"
	"testing"
	"time"
)

func TestRegistryLifecycle(t *testing.T) {
	r := NewRegistry()
	var updates []Info
	r.Subscribe(func(i Info) { updates = append(updates, i) })
	task := r.Add(Task{ParentThreadID: "p", Kind: KindAgent, Title: "Agent", ToolCallID: "c1"})
	if task.Status != Running {
		t.Fatalf("task = %+v", task)
	}
	r.Progress(task.ID)
	finished, ok := r.Finish(task.ID, Completed, "")
	if !ok || finished.Status != Completed {
		t.Fatalf("finished = %+v", finished)
	}
	if len(r.List("p")) != 1 || len(r.List("other")) != 0 {
		t.Fatalf("list = %+v", r.List("p"))
	}
	if len(updates) < 3 {
		t.Fatalf("updates = %d", len(updates))
	}
}

func TestStop(t *testing.T) {
	r := NewRegistry()
	task := r.Add(Task{Kind: KindBash, Title: "sleep"})
	stopped := ""
	r.SetStop(task.ID, func(initiator string) { stopped = initiator })
	if !r.Stop(task.ID, "user") || stopped != "user" {
		t.Fatalf("stopped = %q", stopped)
	}
	r.Finish(task.ID, Killed, "")
	if r.Stop(task.ID, "model") {
		t.Fatal("terminal task should not stop")
	}
}

func TestFormatNotification(t *testing.T) {
	now := time.Now()
	out := FormatNotification(Info{
		ID: "a1", ToolCallID: "c1", Title: `Agent "scan"`, Status: Completed,
		Output: "found <secret> & more", StartedAt: now, EndedAt: now.Add(2 * time.Second),
		Tokens: 100, ToolUses: 3,
	})
	for _, want := range []string{"<task-notification>", "task-id: a1", "status: completed", "found &lt;secret&gt; &amp; more", "<subagent_tokens>100"} {
		if !strings.Contains(out, want) {
			t.Fatalf("notification missing %q:\n%s", want, out)
		}
	}
	failed := FormatNotification(Info{ID: "a2", Title: "Agent", Status: Failed, Error: "boom"})
	if !strings.Contains(failed, "failed: boom") || strings.Contains(failed, "<usage>") {
		t.Fatalf("failed = %s", failed)
	}
}
