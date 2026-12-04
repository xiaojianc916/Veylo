package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/agent"
	"poietica/internal/domain"
)

func waitSnapshot(t *testing.T, a *App, threadID string, what string, ready func(agent.Snapshot) bool) agent.Snapshot {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if snap, ok := a.engine.Snapshot(threadID); ok && ready(snap) {
			return snap
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
	return agent.Snapshot{}
}

func TestPlanPanelApprove(t *testing.T) {
	a := newTestApp(t)
	a.homeWorkspace = t.TempDir()
	a.homeDraft = "plan a change"
	a.SendHome()
	snap := waitSnapshot(t, a, a.threadID, "plan request", func(s agent.Snapshot) bool { return s.Plan != nil })
	if snap.Plan.Title == "" || snap.Plan.Markdown == "" {
		t.Fatalf("plan = %+v", snap.Plan)
	}
	tt := ui.NewTester(a.View(), 1280, 820)
	if !tt.HasText("计划待批准") || !tt.HasText("批准") {
		t.Fatalf("plan panel missing: %q", tt.Texts())
	}
	if err := tt.Click("批准"); err != nil {
		t.Fatalf("click approve: %v", err)
	}
	tt.Frame()
	waitFor(t, "plan run to finish", func() bool { return !a.engine.Active(a.threadID) })
	a.ReloadThread()
	if a.thread.ApprovalMode != domain.ApprovalBuild {
		t.Fatalf("approval mode = %q, want build", a.thread.ApprovalMode)
	}
}

func TestQuestionPanelSubmit(t *testing.T) {
	a := newTestApp(t)
	a.homeWorkspace = t.TempDir()
	a.homeDraft = "ask me which part"
	a.SendHome()
	snap := waitSnapshot(t, a, a.threadID, "question request", func(s agent.Snapshot) bool { return s.Question != nil })
	if len(snap.Question.Questions) != 2 {
		t.Fatalf("questions = %d", len(snap.Question.Questions))
	}
	tt := ui.NewTester(a.View(), 1280, 820)
	if !tt.HasText("这次先改哪一块？") || !tt.HasText("下一题") {
		t.Fatalf("question panel missing: %q", tt.Texts())
	}
	if err := tt.Click("界面"); err != nil {
		t.Fatalf("click option: %v", err)
	}
	tt.Frame()
	if err := tt.Click("下一题"); err != nil {
		t.Fatalf("click next: %v", err)
	}
	tt.Frame()
	if err := tt.Click("要"); err != nil {
		t.Fatalf("click second option: %v", err)
	}
	tt.Frame()
	if err := tt.Click("提交"); err != nil {
		t.Fatalf("click submit: %v", err)
	}
	tt.Frame()
	waitFor(t, "question run to finish", func() bool { return !a.engine.Active(a.threadID) })
	a.ReloadThread()
	joined := ""
	for _, message := range a.messages {
		joined += message.Text() + "\n"
	}
	if !strings.Contains(joined, "收到你的答复") {
		t.Fatalf("transcript = %q", joined)
	}
}
