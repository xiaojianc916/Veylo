package conversation_test

import (
	"context"
	"testing"

	"poietica/internal/agent/core"
	"poietica/internal/contract"
	"poietica/internal/features/conversation"
)

func TestPinAndArchive(t *testing.T) {
	h := openDB(t)
	fake := &fakeSession{}
	m := conversation.New(conversation.Deps{DB: h.DB, Open: func(context.Context, core.SessionID) (conversation.Session, error) {
		return fake, nil
	}})
	ctx := context.Background()
	id, err := m.StartThread(ctx, contract.StartSpec{Title: "T", Workspace: "w"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetPinned(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := m.SetArchived(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	thread, err := m.Thread(ctx, id)
	if err != nil || !thread.Pinned || !thread.Archived {
		t.Fatalf("thread = %+v, %v", thread, err)
	}
	if err := m.SetArchived(ctx, "missing", true); err == nil {
		t.Fatal("missing thread accepted")
	}
}
