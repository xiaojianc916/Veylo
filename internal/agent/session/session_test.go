package session

import (
	"os"
	"path/filepath"
	"testing"

	"poietica/internal/agent/core"
	"poietica/internal/domain"
	"poietica/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestManagerCreateResumeAndProjection(t *testing.T) {
	st := openTestStore(t)
	events := NewSQLiteEventStore(st.DB())
	m := NewManager(st, events)

	s, err := m.Create(domain.Thread{Title: "Session", ApprovalMode: domain.ApprovalBuild})
	if err != nil {
		t.Fatal(err)
	}
	if s.Projection.Mode != "build" || s.Projection.ContextWindow == 0 {
		t.Fatalf("projection = %+v", s.Projection)
	}
	if _, err := m.Append(s.ID, "turn1", core.NewTraceID(), core.EventTurnStarted, core.TurnStartedPayload{TurnNumber: 1, Input: "hi"}); err != nil {
		t.Fatal(err)
	}
	resumed, err := m.Resume(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(resumed.Events) != 2 || resumed.Projection.TurnCount != 1 || resumed.Projection.Status != core.StatusRunning {
		t.Fatalf("resumed = %+v", resumed)
	}
}

func TestManagerForkCopiesThreadAndLinksParent(t *testing.T) {
	st := openTestStore(t)
	m := NewManager(st, NewSQLiteEventStore(st.DB()))
	s, err := m.Create(domain.Thread{Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		if _, err := m.Append(s.ID, "turn", core.NewTraceID(), core.EventUserMessage, core.MessagePayload{MessageID: "m", Role: "user", Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.AppendMessage(domain.Message{ThreadID: s.ID, Role: domain.RoleUser, Parts: []domain.Part{domain.TextPart("hello")}}); err != nil {
		t.Fatal(err)
	}
	fork, err := m.Fork(s.ID, 2, "Fork")
	if err != nil {
		t.Fatal(err)
	}
	if fork.ID == s.ID || fork.Thread.ParentID != s.ID {
		t.Fatalf("fork = %+v", fork.Thread)
	}
	if len(fork.Events) != 1 || fork.Events[0].Type != core.EventSessionForked {
		t.Fatalf("fork events = %+v", fork.Events)
	}
	msgs, err := st.ListMessages(fork.ID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("fork messages = %v, %v", msgs, err)
	}
}

func TestManagerRewindDeletesMessagesAndRecordsEvent(t *testing.T) {
	st := openTestStore(t)
	m := NewManager(st, NewSQLiteEventStore(st.DB()))
	s, err := m.Create(domain.Thread{Title: "Rewind"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := st.AppendMessage(domain.Message{ThreadID: s.ID, Role: domain.RoleUser, Parts: []domain.Part{domain.TextPart("one")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendMessage(domain.Message{ThreadID: s.ID, Role: domain.RoleAssistant, Parts: []domain.Part{domain.TextPart("two")}}); err != nil {
		t.Fatal(err)
	}
	if err := m.RewindConversation(s.ID, first.Seq, "test"); err != nil {
		t.Fatal(err)
	}
	msgs, err := st.ListMessages(s.ID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("messages = %v, %v", msgs, err)
	}
	events, err := m.Events().List(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range events {
		if e.Type == core.EventRewind {
			found = true
		}
	}
	if !found {
		t.Fatal("rewind event missing")
	}
}

func TestCheckpointCreateAndRestore(t *testing.T) {
	st := openTestStore(t)
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "a.txt"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewCheckpointService(NewCheckpointStore(st.DB()), filepath.Join(t.TempDir(), "checkpoints"))
	cp, err := svc.Create("sess", "msg", 1, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if cp.Files != 1 {
		t.Fatalf("files = %d", cp.Files)
	}
	if err := os.WriteFile(filepath.Join(workspace, "a.txt"), []byte("after"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.Restore(cp, workspace); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, "a.txt"))
	if err != nil || string(data) != "before" {
		t.Fatalf("restored = %q, %v", data, err)
	}
	latest, ok, err := svc.Latest("sess", 1)
	if err != nil || !ok || latest.ID != cp.ID {
		t.Fatalf("latest = %+v, %v, %v", latest, ok, err)
	}
}
