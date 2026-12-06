package app

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poietica/internal/base/secret"
	"poietica/internal/contract"
	"poietica/internal/features/conversation"
)

func TestLegacyThreadsImport(t *testing.T) {
	dir := t.TempDir()
	raw, err := sql.Open("sqlite", filepath.Join(dir, "poietica.db"))
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE threads (id TEXT PRIMARY KEY, title TEXT, workspace TEXT, profile_id TEXT,
			approval_mode TEXT, mode TEXT, effort TEXT, goal TEXT, pinned INTEGER, archived INTEGER,
			side INTEGER, parent_id TEXT, created_at INTEGER, updated_at INTEGER, message_count INTEGER, preview TEXT)`,
		`CREATE TABLE messages (id TEXT PRIMARY KEY, thread_id TEXT, seq INTEGER, role TEXT, parts TEXT,
			status TEXT, model TEXT, input_tokens INTEGER, output_tokens INTEGER, created_at INTEGER)`,
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UnixMilli()
	if _, err := raw.Exec(`INSERT INTO threads VALUES ('th_old','Old conversation','/w','','build','chat','','',
		1,0,0,'',?,?,2,'hello')`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO messages VALUES ('m1','th_old',1,'user','[{"kind":"text","text":"hello"}]',
		'complete','',0,0,?)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO messages VALUES ('m2','th_old',2,'assistant','[{"kind":"text","text":"hi"},{"kind":"tool_call","tool_call":{"id":"c1","name":"read_file","arguments":"{}","status":"done","result":"body"}}]',
		'complete','m',1,2,?)`, now); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(Options{DataDir: dir, Version: "test", Logger: logger, Keychain: secret.NewMemoryBackend()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	thread, err := a.conv.Thread(context.Background(), contract.ThreadID("th_old"))
	if err != nil || thread.Title != "Old conversation" || !thread.Pinned {
		t.Fatalf("thread = %+v, %v", thread, err)
	}
	events, err := conversation.NewEventLog(a.convDB.DB).Read(context.Background(), "th_old", 0, 0)
	if err != nil || len(events) != 3 {
		t.Fatalf("events = %d, %v", len(events), err)
	}
	joined := ""
	for _, event := range events {
		joined += string(event.Payload)
	}
	for _, want := range []string{"hello", "hi", "read_file", "body"} {
		if !strings.Contains(joined, want) {
			t.Errorf("event payload missing %q: %s", want, joined)
		}
	}
	// The marker makes the import run once.
	if n, err := a.conv.ImportLegacy(context.Background(), sqlLegacyConversations{a: a}); err != nil || n != 0 {
		t.Fatalf("second import = %d, %v", n, err)
	}
}
