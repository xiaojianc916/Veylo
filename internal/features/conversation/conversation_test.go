package conversation_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/agent/store"
	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/contract"
	"veylo/internal/features/conversation"
)

func openDB(t *testing.T) *db.Handle {
	t.Helper()
	h, err := db.OpenWithMigrations(context.Background(), db.OpenOptions{
		Path:       filepath.Join(t.TempDir(), "c.db"),
		Migrations: conversation.Migrations(),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

func TestEventLogRoundTrip(t *testing.T) {
	h := openDB(t)
	log := conversation.NewEventLog(h.DB)
	ctx := context.Background()
	sid := core.NewSessionID()
	at := time.Now().UTC().Truncate(time.Second)
	events := []core.SessionEvent{
		{Session: sid, Seq: 1, Type: core.TypeSessionCreated, At: at, Payload: json.RawMessage(`{"thread":"t"}`)},
		{Session: sid, Seq: 2, Type: core.TypeMessageUser, Turn: "turn", Step: 0, At: at, Payload: json.RawMessage(`{"message":{}}`)},
	}
	if err := log.Append(ctx, sid, core.Chain(events)); err != nil {
		t.Fatalf("Append: %v", err)
	}
	head, err := log.Head(ctx, sid)
	if err != nil || head != 2 {
		t.Fatalf("Head = %d, %v", head, err)
	}
	got, err := log.Read(ctx, sid, 1, 0)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 1 || got[0].Seq != 2 || got[0].Type != core.TypeMessageUser {
		t.Fatalf("read = %+v", got)
	}
	if !got[0].At.Equal(at) {
		t.Fatalf("time = %v, want %v", got[0].At, at)
	}
	if err := log.Delete(ctx, sid); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if head, _ := log.Head(ctx, sid); head != 0 {
		t.Fatal("events survived Delete")
	}
}

func TestSnapshotsAndDrafts(t *testing.T) {
	h := openDB(t)
	ctx := context.Background()
	sid := core.NewSessionID()
	snaps := conversation.NewSnapshots(h.DB)
	_ = snaps.Save(ctx, store.Snapshot{Session: sid, Seq: 10, ProjVersion: 1, Data: json.RawMessage(`{"x":1}`)})
	snap, err := snaps.Load(ctx, sid, 1)
	if err != nil || snap.Seq != 10 {
		t.Fatalf("Load = %+v, %v", snap, err)
	}
	if _, err := snaps.Load(ctx, sid, 2); err == nil {
		t.Fatal("snapshot from another projection version loaded")
	}

	drafts := conversation.NewDrafts(h.DB)
	_ = drafts.Put(ctx, store.Draft{Session: sid, Step: 2, Text: "partial"})
	draft, ok, err := drafts.Get(ctx, sid)
	if err != nil || !ok || draft.Text != "partial" || draft.Step != 2 {
		t.Fatalf("Get = %+v, %v, %v", draft, ok, err)
	}
	_ = drafts.Clear(ctx, sid)
	if _, ok, _ := drafts.Get(ctx, sid); ok {
		t.Fatal("draft survived Clear")
	}
}

// fakeSession records appends and submits.
type fakeSession struct {
	appended []core.SessionEvent
	submits  []session.TurnInput
	closed   bool
}

func (f *fakeSession) Append(_ context.Context, events ...core.SessionEvent) error {
	f.appended = append(f.appended, events...)
	return nil
}
func (f *fakeSession) Submit(_ context.Context, in session.TurnInput) error {
	f.submits = append(f.submits, in)
	return nil
}
func (f *fakeSession) Snapshot() session.Projection { return session.Projection{} }
func (f *fakeSession) Subscribe(session.SubOptions) *session.Subscription {
	return nil
}
func (f *fakeSession) Seq() uint64                    { return 0 }
func (f *fakeSession) Cancel(string)                  {}
func (f *fakeSession) Close()                         { f.closed = true }
func (f *fakeSession) Recent(int) []core.SessionEvent { return nil }
func (f *fakeSession) Respond(_ context.Context, _ core.InteractionID, _ core.Response) error {
	return nil
}
func (f *fakeSession) Rewind(_ context.Context, _ core.TurnID, _ map[string]bool) (session.RestoreResult, error) {
	return session.RestoreResult{}, nil
}
func (f *fakeSession) PlanRestore(_ context.Context, _ core.TurnID) (session.RestorePlan, error) {
	return session.RestorePlan{}, nil
}
func (f *fakeSession) ID() core.SessionID { return "" }
func (f *fakeSession) Fork(_ context.Context, _ uint64) (*session.Actor, error) {
	return nil, nil
}
func (f *fakeSession) ForkTurn(_ context.Context, _ string) (*session.Actor, error) {
	return nil, nil
}

func TestModuleStartsThreadAndSubmits(t *testing.T) {
	h := openDB(t)
	b := bus.New()
	defer b.Close()
	fake := &fakeSession{}
	m := conversation.New(conversation.Deps{
		DB:   h.DB,
		Bus:  b,
		Open: func(ctx context.Context, id core.SessionID) (conversation.Session, error) { return fake, nil },
	})

	created := make(chan contract.ThreadCreated, 1)
	sub := bus.Subscribe[contract.ThreadCreated](b, bus.Policy[contract.ThreadCreated]{Buffer: 1})
	defer sub.Close()

	id, err := m.StartThread(context.Background(), contract.StartSpec{
		Workspace: "w1", Origin: contract.OriginUser, Title: "First",
	})
	if err != nil {
		t.Fatalf("StartThread: %v", err)
	}
	select {
	case ev := <-sub.Events():
		created <- ev
	case <-time.After(time.Second):
		t.Fatal("ThreadCreated was not published")
	}
	if ev := <-created; ev.Thread != id || ev.Origin != contract.OriginUser {
		t.Fatalf("event = %+v", ev)
	}
	if len(fake.appended) != 1 || fake.appended[0].Type != core.TypeSessionCreated {
		t.Fatalf("session.created = %+v", fake.appended)
	}
	thread, err := m.Thread(context.Background(), id)
	if err != nil || thread.Title != "First" || thread.Workspace != "w1" {
		t.Fatalf("thread = %+v, %v", thread, err)
	}
	if err := m.Submit(context.Background(), id, "hello"); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if len(fake.submits) != 1 || fake.submits[0].Text != "hello" {
		t.Fatalf("submits = %+v", fake.submits)
	}
	if list, err := m.ListThreads(context.Background(), false); err != nil || len(list) != 1 {
		t.Fatalf("ListThreads = %+v, %v", list, err)
	}
	if err := m.Rename(context.Background(), id, "Renamed"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if thread, _ := m.Thread(context.Background(), id); thread.Title != "Renamed" {
		t.Fatalf("title = %q", thread.Title)
	}
	if err := m.Delete(context.Background(), id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !fake.closed {
		t.Fatal("session was not closed on delete")
	}
	if _, err := m.Thread(context.Background(), id); err == nil {
		t.Fatal("deleted thread still readable")
	}
}

func TestStartMarksInterrupted(t *testing.T) {
	h := openDB(t)
	ctx := context.Background()
	if _, err := h.DB.Write().ExecContext(ctx,
		`INSERT INTO threads (id, title, workspace, run_state, created_at, updated_at) VALUES ('t1','x','',?,0,0)`,
		"running"); err != nil {
		t.Fatal(err)
	}
	m := conversation.New(conversation.Deps{DB: h.DB})
	if err := m.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var state string
	_ = h.DB.Read().QueryRowContext(ctx, `SELECT run_state FROM threads WHERE id='t1'`).Scan(&state)
	if state != "interrupted" {
		t.Fatalf("run_state = %q", state)
	}
}

func TestInteractorWithoutBrokerDenies(t *testing.T) {
	inter := conversation.NewInteractor(nil)
	resp, err := inter.Request(context.Background(), core.Interaction{})
	if err != nil || resp.Answered {
		t.Fatalf("response = %+v, %v", resp, err)
	}
}

func TestUsageEventsAndWatcherPublish(t *testing.T) {
	h := openDB(t)
	ctx := context.Background()
	sid := core.NewSessionID()
	actor, err := session.NewActor(ctx, session.ActorDeps{Log: conversation.NewEventLog(h.DB)}, sid)
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	b := bus.New()
	defer b.Close()
	m := conversation.New(conversation.Deps{
		DB: h.DB, Bus: b,
		Open: func(ctx context.Context, id core.SessionID) (conversation.Session, error) {
			return actor, nil
		},
	})
	sub := bus.Subscribe[contract.TurnFinished](b, bus.Policy[contract.TurnFinished]{Buffer: 4})
	defer sub.Close()
	if _, err := m.Session(ctx, contract.ThreadID(sid)); err != nil {
		t.Fatalf("Session: %v", err)
	}
	turn := core.NewTurnID()
	payload := mustJSON(core.TurnEndedData{
		Status: "completed", Usage: core.TokenUsage{InputTokens: 12, OutputTokens: 7}, Model: "m",
	})
	if err := actor.Append(ctx, core.SessionEvent{Type: core.TypeTurnEnded, Turn: turn, Payload: payload}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	select {
	case ev := <-sub.Events():
		if ev.Thread != contract.ThreadID(sid) || ev.Turn != string(turn) ||
			ev.Usage.InputTokens != 12 || ev.Model != "m" {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("TurnFinished was not published")
	}
	events, err := m.UsageEvents(ctx)
	if err != nil || len(events) != 1 || events[0].Usage.OutputTokens != 7 {
		t.Fatalf("UsageEvents = %+v, %v", events, err)
	}
}

func mustJSON(v any) []byte {
	raw, _ := json.Marshal(v)
	return raw
}

func TestThreadKeepsModeAndHeadless(t *testing.T) {
	h := openDB(t)
	fake := &fakeSession{}
	m := conversation.New(conversation.Deps{
		DB: h.DB,
		Open: func(context.Context, core.SessionID) (conversation.Session, error) {
			return fake, nil
		},
	})
	id, err := m.StartThread(context.Background(), contract.StartSpec{
		Workspace: "w1", Origin: contract.OriginAutomation, Title: "Auto",
		Mode: contract.ModeAutoEdit, Headless: true,
	})
	if err != nil {
		t.Fatalf("StartThread: %v", err)
	}
	thread, err := m.Thread(context.Background(), id)
	if err != nil {
		t.Fatalf("Thread: %v", err)
	}
	if thread.Mode != string(contract.ModeAutoEdit) || !thread.Headless {
		t.Fatalf("thread = %+v", thread)
	}
	if err := m.Submit(context.Background(), id, "run"); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if len(fake.submits) != 1 || fake.submits[0].Mode != string(contract.ModeAutoEdit) {
		t.Fatalf("submits = %+v", fake.submits)
	}
}

// TestModelUsageReachesTheLedger covers the side-call ledger: a compaction is a
// real model call, and its usage must land in the usage module without pretending
// a turn happened.
func TestModelUsageReachesTheLedger(t *testing.T) {
	h := openDB(t)
	ctx := context.Background()
	sid := core.NewSessionID()
	actor, err := session.NewActor(ctx, session.ActorDeps{Log: conversation.NewEventLog(h.DB)}, sid)
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	b := bus.New()
	defer b.Close()
	m := conversation.New(conversation.Deps{
		DB: h.DB, Bus: b,
		Open: func(context.Context, core.SessionID) (conversation.Session, error) { return actor, nil },
	})
	if _, err := m.Session(ctx, contract.ThreadID(sid)); err != nil {
		t.Fatalf("Session: %v", err)
	}
	sub := bus.Subscribe[contract.TurnFinished](b, bus.Policy[contract.TurnFinished]{Buffer: 4})
	defer sub.Close()
	if err := actor.Append(ctx, core.SessionEvent{
		Type: core.TypeModelUsage,
		Payload: mustJSON(core.ModelUsageData{
			Purpose: "compaction:cached", Model: "compact-model",
			Usage: core.TokenUsage{InputTokens: 900, OutputTokens: 40},
		}),
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	select {
	case ev := <-sub.Events():
		if !strings.HasPrefix(ev.Turn, "side:") {
			t.Fatalf("turn key = %q, want a side key", ev.Turn)
		}
		if ev.Usage.InputTokens != 900 || ev.Model != "compact-model" {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("model.usage was not published")
	}
	events, err := m.UsageEvents(ctx)
	if err != nil {
		t.Fatalf("UsageEvents: %v", err)
	}
	found := false
	for _, ev := range events {
		if ev.Usage.InputTokens == 900 && strings.HasPrefix(ev.Turn, "side:") {
			found = true
		}
	}
	if !found {
		t.Fatalf("backfill missed the side call: %+v", events)
	}
}
