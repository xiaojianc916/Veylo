package conversation_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/contract"
	"poietica/internal/features/conversation"
)

type legacySource struct{ threads []conversation.LegacyThread }

func (l legacySource) LegacyThreads() ([]conversation.LegacyThread, error) {
	return l.threads, nil
}

func TestImportLegacyThreadsAndMessages(t *testing.T) {
	h := openDB(t)
	m := conversation.New(conversation.Deps{DB: h.DB})
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	source := legacySource{threads: []conversation.LegacyThread{{
		ID: "th_old", Title: "Old thread", Workspace: "/w", Pinned: true, Archived: true,
		CreatedAt: at, UpdatedAt: at.Add(time.Minute),
		Messages: []conversation.LegacyMessage{
			{Role: "user", CreatedAt: at, Parts: []conversation.LegacyPart{{Kind: "text", Text: "hello"}}},
			{Role: "assistant", CreatedAt: at.Add(time.Second), Parts: []conversation.LegacyPart{
				{Kind: "text", Text: "running"},
				{Kind: "tool_call", Call: &conversation.LegacyToolCall{
					ID: "call1", Name: "read_file", Arguments: `{"path":"a"}`, Status: "done", Result: "file body",
				}},
			}},
		},
	}}}
	n, err := m.ImportLegacy(ctx, source)
	if err != nil || n != 1 {
		t.Fatalf("ImportLegacy = %d, %v", n, err)
	}
	thread, err := m.Thread(ctx, "th_old")
	if err != nil || !thread.Pinned || !thread.Archived || thread.Workspace != "/w" {
		t.Fatalf("thread = %+v, %v", thread, err)
	}
	events, err := conversation.NewEventLog(h.DB).Read(ctx, core.SessionID("th_old"), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("events = %d, %+v", len(events), events)
	}
	if events[0].Type != core.TypeSessionCreated || events[1].Type != core.TypeMessageUser ||
		events[2].Type != core.TypeMessageAssistant {
		t.Fatalf("event types = %v %v %v", events[0].Type, events[1].Type, events[2].Type)
	}
	var payload core.MessageData
	if err := json.Unmarshal(events[2].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Message.Role != core.RoleAssistant || len(payload.Message.Parts) != 3 {
		t.Fatalf("message = %+v", payload.Message)
	}
	result := payload.Message.Parts[2].Result
	if result == nil || result.CallID != "call1" || len(result.Content) != 1 || result.Content[0].Text != "file body" {
		t.Fatalf("result = %+v", result)
	}
	// The marker makes the import idempotent.
	if n, err := m.ImportLegacy(ctx, source); err != nil || n != 0 {
		t.Fatalf("second import = %d, %v", n, err)
	}
}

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
