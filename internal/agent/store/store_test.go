package store

import (
	"bytes"
	"context"
	"io"
	"testing"

	"poietica/internal/agent/core"
	"poietica/internal/kit/errs"
)

func ev(typ core.SessionEventType, payload any) core.SessionEvent {
	var raw []byte
	if payload != nil {
		raw = []byte(`{}`)
	}
	return core.SessionEvent{Type: typ, Payload: raw}
}

func TestAppendAssignsSequences(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	sid := core.NewSessionID()
	events := []core.SessionEvent{ev(core.TypeSessionCreated, nil), ev(core.TypeTurnStarted, nil)}
	if err := m.Append(ctx, sid, events); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if events[0].Seq != 1 || events[1].Seq != 2 {
		t.Fatalf("sequences = %d, %d", events[0].Seq, events[1].Seq)
	}
	head, err := m.Head(ctx, sid)
	if err != nil || head != 2 {
		t.Fatalf("Head = %d, %v", head, err)
	}
}

func TestAppendRejectsOutOfOrder(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	sid := core.NewSessionID()
	_ = m.Append(ctx, sid, []core.SessionEvent{ev(core.TypeTurnStarted, nil)})
	err := m.Append(ctx, sid, []core.SessionEvent{{Seq: 1, Type: core.TypeTurnEnded}})
	if !errs.Is(err, errs.ErrConflict) {
		t.Fatalf("error = %v, want conflict", err)
	}
}

func TestReadUsesCursor(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	sid := core.NewSessionID()
	_ = m.Append(ctx, sid, []core.SessionEvent{
		ev(core.TypeMessageUser, nil), ev(core.TypeMessageAssistant, nil), ev(core.TypeToolStarted, nil),
	})
	got, err := m.Read(ctx, sid, 1, 0)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 2 || got[0].Seq != 2 {
		t.Fatalf("after 1 = %d events, first seq %d", len(got), got[0].Seq)
	}
	got, _ = m.Read(ctx, sid, 0, 1)
	if len(got) != 1 {
		t.Fatalf("limit 1 returned %d", len(got))
	}
}

func TestSnapshotRequiresVersion(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	sid := core.NewSessionID()
	if err := m.Save(ctx, Snapshot{Session: sid, Seq: 10, ProjVersion: 2, Data: []byte(`{"ok":true}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Load(ctx, sid, 2); err != nil {
		t.Fatalf("Load v2: %v", err)
	}
	if _, err := m.Load(ctx, sid, 1); !errs.Is(err, errs.ErrNotFound) {
		t.Fatalf("Load v1 = %v, want not found", err)
	}
}

func TestDrafts(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	drafts := m.Drafts()
	sid := core.NewSessionID()
	if err := drafts.Put(ctx, Draft{Session: sid, Step: 3, Text: "partial"}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := drafts.Get(ctx, sid)
	if err != nil || !ok || got.Text != "partial" || got.Step != 3 {
		t.Fatalf("Get = %+v, %v, %v", got, ok, err)
	}
	if err := drafts.Clear(ctx, sid); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := drafts.Get(ctx, sid); ok {
		t.Fatal("draft survived Clear")
	}
}

func TestBlobs(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	blobs := m.Blobs()
	ref, err := blobs.Put(ctx, bytes.NewReader([]byte("artifact")))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if ref.Size != 8 || ref.Hash == "" {
		t.Fatalf("ref = %+v", ref)
	}
	if !blobs.Has(ctx, ref.Hash) {
		t.Fatal("Has false after Put")
	}
	rc, err := blobs.Open(ctx, ref.Hash)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if string(data) != "artifact" {
		t.Fatalf("content = %q", data)
	}
	if _, err := blobs.Open(ctx, "missing"); !errs.Is(err, errs.ErrNotFound) {
		t.Fatalf("missing blob = %v", err)
	}
}
