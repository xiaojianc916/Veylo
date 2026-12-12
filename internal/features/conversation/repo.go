package conversation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/store"
	"veylo/internal/base/db"
	"veylo/internal/contract"
	"veylo/internal/kit/errs"
)

func (m *Module) Thread(ctx context.Context, id contract.ThreadID) (Thread, error) {
	row := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT id, title, workspace, folder, pinned, archived, unread, mode, headless, run_state, last_opened_at, created_at, updated_at
		 FROM threads WHERE id = ?`, string(id))
	t, err := scanThread(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Thread{}, errs.Newf(errs.ErrNotFound, "thread %s", id)
	}
	return t, err
}

// ListThreads returns threads newest first.
func (m *Module) ListThreads(ctx context.Context, includeArchived bool) ([]Thread, error) {
	query := `SELECT id, title, workspace, folder, pinned, archived, unread, mode, headless, run_state, last_opened_at, created_at, updated_at
	          FROM threads`
	if !includeArchived {
		query += ` WHERE archived = 0`
	}
	query += ` ORDER BY pinned DESC, updated_at DESC`
	rows, err := m.deps.DB.Read().QueryContext(ctx, query)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []Thread
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, db.Classify(err)
		}
		out = append(out, t)
	}
	return out, db.Classify(rows.Err())
}

func (m *Module) Rename(ctx context.Context, id contract.ThreadID, title string) error {
	res, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET title = ?, updated_at = ? WHERE id = ?`,
		title, m.deps.Time().Unix(), string(id))
	if err != nil {
		return db.Classify(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Newf(errs.ErrNotFound, "thread %s", id)
	}
	return nil
}

// Delete removes a thread and its session log.
func (m *Module) Delete(ctx context.Context, id contract.ThreadID) error {
	m.mu.Lock()
	if sess, ok := m.sessions[id]; ok {
		sess.Close()
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	err := m.deps.DB.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM session_events WHERE session = ?`, string(id)); err != nil {
			return err
		}
		_, _ = tx.ExecContext(ctx, `DELETE FROM session_snapshots WHERE session = ?`, string(id))
		_, _ = tx.ExecContext(ctx, `DELETE FROM session_drafts WHERE session = ?`, string(id))
		if err := NewRuleStore(m.deps.DB).deleteSessionRules(ctx, tx, string(id)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM threads WHERE id = ?`, string(id))
		return err
	})
	if err == nil && m.deps.Blobs != nil {
		_ = m.deps.Blobs.UnrefOwner(ctx, string(id))
	}
	return err
}

type scanner interface{ Scan(dest ...any) error }

func scanThread(s scanner) (Thread, error) {
	var t Thread
	var id, workspace string
	var created, updated, lastOpened int64
	var pinned, archived, unread, headless int
	if err := s.Scan(&id, &t.Title, &workspace, &t.Folder, &pinned, &archived, &unread,
		&t.Mode, &headless, &t.RunState, &lastOpened, &created, &updated); err != nil {
		return Thread{}, err
	}
	t.ID = contract.ThreadID(id)
	t.Workspace = contract.WorkspaceID(workspace)
	t.Pinned = pinned != 0
	t.Archived = archived != 0
	t.Unread = unread != 0
	t.Headless = headless != 0
	if lastOpened > 0 {
		t.LastOpenedAt = time.Unix(lastOpened, 0)
	}
	t.CreatedAt = time.Unix(created, 0)
	t.UpdatedAt = time.Unix(updated, 0)
	return t, nil
}

// EventLog implements store.EventLog over SQLite. Appends are grouped: calls
// that arrive within a few milliseconds share one transaction, which is what
// keeps synchronous=FULL affordable while still committing tool.started before
// the tool runs.
type EventLog struct {
	db *db.DB

	mu       sync.Mutex
	queue    []*appendBatch
	flushing bool
}

type appendBatch struct {
	session core.SessionID
	events  []core.SessionEvent
	done    chan error
}

// groupWindow is the longest an append waits for company. The plan caps a
// group at 20ms; a smaller window keeps interactive turns snappy.
const groupWindow = 8 * time.Millisecond

func NewEventLog(d *db.DB) *EventLog { return &EventLog{db: d} }

var _ store.EventLog = (*EventLog)(nil)

// Append writes events, waiting for their commit. Events from different calls
// that overlap are written in one transaction, but a caller never returns
// before its own rows are durable.
func (l *EventLog) Append(ctx context.Context, sessionID core.SessionID, events []core.SessionEvent) error {
	if len(events) == 0 {
		return nil
	}
	batch := &appendBatch{session: sessionID, events: events, done: make(chan error, 1)}
	l.mu.Lock()
	l.queue = append(l.queue, batch)
	if !l.flushing {
		l.flushing = true
		if len(l.queue) >= 64 {
			go l.flush()
		} else {
			time.AfterFunc(groupWindow, l.flush)
		}
	}
	l.mu.Unlock()
	select {
	case err := <-batch.done:
		return err
	case <-ctx.Done():
		// The write is already queued; report the caller's cancellation but let
		// the batch finish so a later reader sees a consistent log.
		return ctx.Err()
	}
}

func (l *EventLog) flush() {
	l.mu.Lock()
	batches := l.queue
	l.queue = nil
	l.flushing = false
	l.mu.Unlock()
	if len(batches) == 0 {
		return
	}
	err := l.db.Tx(context.Background(), func(tx *sql.Tx) error {
		for _, b := range batches {
			for _, e := range b.events {
				if _, err := tx.ExecContext(context.Background(),
					`INSERT INTO session_events (session, seq, parent, type, turn, step, at, payload)
					 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					string(e.Session), int64(e.Seq), int64(e.Parent), string(e.Type), string(e.Turn), e.Step,
					e.At.Format(time.RFC3339Nano), string(e.Payload)); err != nil {
					return db.Classify(err)
				}
			}
		}
		return nil
	})
	for _, b := range batches {
		b.done <- err
	}
}

// Read returns events after afterSeq.
func (l *EventLog) Read(ctx context.Context, sessionID core.SessionID, afterSeq uint64, limit int) ([]core.SessionEvent, error) {
	query := `SELECT session, seq, parent, type, turn, step, at, payload
	          FROM session_events WHERE session = ? AND seq > ? ORDER BY seq`
	args := []any{string(sessionID), int64(afterSeq)}
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := l.db.Read().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []core.SessionEvent
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, db.Classify(err)
		}
		out = append(out, ev)
	}
	return out, db.Classify(rows.Err())
}

func (l *EventLog) Head(ctx context.Context, sessionID core.SessionID) (uint64, error) {
	var seq int64
	err := l.db.Read().QueryRowContext(ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM session_events WHERE session = ?`, string(sessionID)).Scan(&seq)
	if err != nil {
		return 0, db.Classify(err)
	}
	return uint64(seq), nil
}

func (l *EventLog) Delete(ctx context.Context, sessionID core.SessionID) error {
	return l.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM session_events WHERE session = ?`, string(sessionID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM session_snapshots WHERE session = ?`, string(sessionID)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM session_drafts WHERE session = ?`, string(sessionID))
		return err
	})
}

func scanEvent(s scanner) (core.SessionEvent, error) {
	var e core.SessionEvent
	var session, typ, turn, at string
	var seq, parent int64
	var payload string
	if err := s.Scan(&session, &seq, &parent, &typ, &turn, &e.Step, &at, &payload); err != nil {
		return core.SessionEvent{}, err
	}
	e.Session = core.SessionID(session)
	e.Seq = uint64(seq)
	e.Parent = uint64(parent)
	e.Type = core.SessionEventType(typ)
	e.Turn = core.TurnID(turn)
	e.At, _ = time.Parse(time.RFC3339Nano, at)
	if payload != "" {
		e.Payload = json.RawMessage(payload)
	}
	return e, nil
}

// Snapshots implements store.SnapshotStore over SQLite.
type Snapshots struct{ db *db.DB }

func NewSnapshots(d *db.DB) *Snapshots { return &Snapshots{db: d} }

var _ store.SnapshotStore = (*Snapshots)(nil)

// Load returns the newest snapshot of the requested projection version.
func (s *Snapshots) Load(ctx context.Context, sessionID core.SessionID, projVersion int) (store.Snapshot, error) {
	row := s.db.Read().QueryRowContext(ctx,
		`SELECT session, seq, proj_version, data FROM session_snapshots
		 WHERE session = ? AND proj_version = ?`, string(sessionID), projVersion)
	var snap store.Snapshot
	var session, data string
	var seq int64
	if err := row.Scan(&session, &seq, &snap.ProjVersion, &data); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.Snapshot{}, errs.ErrNotFound
		}
		return store.Snapshot{}, db.Classify(err)
	}
	snap.Session = core.SessionID(session)
	snap.Seq = uint64(seq)
	snap.Data = json.RawMessage(data)
	return snap, nil
}

// Save upserts a snapshot.
func (s *Snapshots) Save(ctx context.Context, snapshot store.Snapshot) error {
	_, err := s.db.Write().ExecContext(ctx,
		`INSERT INTO session_snapshots (session, seq, proj_version, data) VALUES (?, ?, ?, ?)
		 ON CONFLICT(session) DO UPDATE SET seq = excluded.seq, proj_version = excluded.proj_version, data = excluded.data`,
		string(snapshot.Session), int64(snapshot.Seq), snapshot.ProjVersion, string(snapshot.Data))
	return db.Classify(err)
}

// Drafts implements store.DraftStore over SQLite.
type Drafts struct{ db *db.DB }

func NewDrafts(d *db.DB) *Drafts { return &Drafts{db: d} }

var _ store.DraftStore = (*Drafts)(nil)

func (d *Drafts) Put(ctx context.Context, draft store.Draft) error {
	_, err := d.db.Write().ExecContext(ctx,
		`INSERT INTO session_drafts (session, step, text, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(session) DO UPDATE SET step = excluded.step, text = excluded.text, updated_at = excluded.updated_at`,
		string(draft.Session), draft.Step, draft.Text, time.Now().Unix())
	return db.Classify(err)
}

func (d *Drafts) Get(ctx context.Context, sessionID core.SessionID) (store.Draft, bool, error) {
	row := d.db.Read().QueryRowContext(ctx,
		`SELECT step, text FROM session_drafts WHERE session = ?`, string(sessionID))
	var draft store.Draft
	if err := row.Scan(&draft.Step, &draft.Text); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.Draft{}, false, nil
		}
		return store.Draft{}, false, db.Classify(err)
	}
	draft.Session = sessionID
	return draft, true, nil
}

func (d *Drafts) Clear(ctx context.Context, sessionID core.SessionID) error {
	_, err := d.db.Write().ExecContext(ctx, `DELETE FROM session_drafts WHERE session = ?`, string(sessionID))
	return db.Classify(err)
}

func encode(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}
