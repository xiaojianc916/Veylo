// Package session owns the append-only event log and the session lifecycle:
// create, resume, fork, rewind, and file checkpoints. It is the persistence
// half of ZCode's session/event-store layer.
package session

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"poietica/internal/agent/core"
)

// SQLiteEventStore is the durable core.EventStore. It assigns sequence
// numbers under one connection, so events are totally ordered per session.
type SQLiteEventStore struct {
	db *sql.DB
}

// NewSQLiteEventStore wraps a database handle.
func NewSQLiteEventStore(db *sql.DB) *SQLiteEventStore { return &SQLiteEventStore{db: db} }

// Append writes e and returns it with its sequence number.
func (s *SQLiteEventStore) Append(e core.Event) (core.Event, error) {
	if e.ID == "" {
		e.ID = core.NewEventID().S()
	}
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now()
	}
	payload := string(e.Payload)
	tx, err := s.db.Begin()
	if err != nil {
		return core.Event{}, err
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(sequence),0)+1 FROM session_events WHERE session_id=?`, e.SessionID).Scan(&seq); err != nil {
		return core.Event{}, err
	}
	e.Sequence = seq
	if _, err := tx.Exec(`INSERT INTO session_events
		(id, session_id, turn_id, type, timestamp, trace_id, sequence, payload, visibility, source)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.SessionID, e.TurnID, string(e.Type), e.Timestamp.UnixMilli(), e.TraceID,
		seq, payload, e.Visibility, e.Source); err != nil {
		return core.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return core.Event{}, err
	}
	return e, nil
}

// List returns a session's events in sequence order.
func (s *SQLiteEventStore) List(sessionID string) ([]core.Event, error) {
	return s.ListAfter(sessionID, 0)
}

// ListAfter returns events with sequence greater than after.
func (s *SQLiteEventStore) ListAfter(sessionID string, after int64) ([]core.Event, error) {
	rows, err := s.db.Query(`SELECT id, session_id, turn_id, type, timestamp, trace_id, sequence, payload, visibility, source
		FROM session_events WHERE session_id=? AND sequence>? ORDER BY sequence`, sessionID, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LatestSequence returns the newest sequence, or zero.
func (s *SQLiteEventStore) LatestSequence(sessionID string) (int64, error) {
	var seq sql.NullInt64
	err := s.db.QueryRow(`SELECT MAX(sequence) FROM session_events WHERE session_id=?`, sessionID).Scan(&seq)
	if err != nil {
		return 0, err
	}
	return seq.Int64, nil
}

// DeleteSession removes a session's log.
func (s *SQLiteEventStore) DeleteSession(sessionID string) error {
	_, err := s.db.Exec(`DELETE FROM session_events WHERE session_id=?`, sessionID)
	return err
}

func scanEvent(row interface{ Scan(...any) error }) (core.Event, error) {
	var e core.Event
	var typ, payload string
	var ts int64
	if err := row.Scan(&e.ID, &e.SessionID, &e.TurnID, &typ, &ts, &e.TraceID, &e.Sequence, &payload, &e.Visibility, &e.Source); err != nil {
		return core.Event{}, err
	}
	e.Type = core.EventType(typ)
	e.Timestamp = time.UnixMilli(ts)
	if payload != "" {
		e.Payload = json.RawMessage(payload)
	}
	return e, nil
}

// MemoryEventStore is a deterministic in-memory store for tests and for
// throwaway side sessions.
type MemoryEventStore struct {
	mu     sync.Mutex
	events map[string][]core.Event
	next   int64
}

// NewMemoryEventStore returns an empty store.
func NewMemoryEventStore() *MemoryEventStore {
	return &MemoryEventStore{events: map[string][]core.Event{}}
}

// Append implements core.EventStore.
func (m *MemoryEventStore) Append(e core.Event) (core.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.ID == "" {
		e.ID = core.NewEventID().S()
	}
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now()
	}
	m.next++
	e.Sequence = m.next
	m.events[e.SessionID] = append(m.events[e.SessionID], e)
	return e, nil
}

// List implements core.EventStore.
func (m *MemoryEventStore) List(sessionID string) ([]core.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]core.Event(nil), m.events[sessionID]...), nil
}

// ListAfter implements core.EventStore.
func (m *MemoryEventStore) ListAfter(sessionID string, after int64) ([]core.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []core.Event
	for _, e := range m.events[sessionID] {
		if e.Sequence > after {
			out = append(out, e)
		}
	}
	return out, nil
}

// LatestSequence implements core.EventStore.
func (m *MemoryEventStore) LatestSequence(sessionID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var seq int64
	for _, e := range m.events[sessionID] {
		if e.Sequence > seq {
			seq = e.Sequence
		}
	}
	return seq, nil
}

// DeleteSession implements core.EventStore.
func (m *MemoryEventStore) DeleteSession(sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.events, sessionID)
	return nil
}

// Checkpoint is a file snapshot anchored to a message sequence.
type Checkpoint struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	MessageID string    `json:"message_id"`
	Sequence  int64     `json:"sequence"`
	Path      string    `json:"path"`
	Files     int       `json:"files"`
	CreatedAt time.Time `json:"created_at"`
}

// CheckpointStore persists checkpoint metadata.
type CheckpointStore struct{ db *sql.DB }

// NewCheckpointStore wraps a database handle.
func NewCheckpointStore(db *sql.DB) *CheckpointStore { return &CheckpointStore{db: db} }

// Add inserts a checkpoint.
func (s *CheckpointStore) Add(c Checkpoint) (Checkpoint, error) {
	if c.ID == "" {
		c.ID = core.NewID("cp")
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	_, err := s.db.Exec(`INSERT INTO session_checkpoints
		(id, session_id, message_id, sequence, path, files, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.SessionID, c.MessageID, c.Sequence, c.Path, c.Files, c.CreatedAt.UnixMilli())
	if err != nil {
		return Checkpoint{}, fmt.Errorf("add checkpoint: %w", err)
	}
	return c, nil
}

// List returns a session's checkpoints oldest first.
func (s *CheckpointStore) List(sessionID string) ([]Checkpoint, error) {
	rows, err := s.db.Query(`SELECT id, session_id, message_id, sequence, path, files, created_at
		FROM session_checkpoints WHERE session_id=? ORDER BY sequence`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Checkpoint
	for rows.Next() {
		var c Checkpoint
		var created int64
		if err := rows.Scan(&c.ID, &c.SessionID, &c.MessageID, &c.Sequence, &c.Path, &c.Files, &created); err != nil {
			return nil, err
		}
		c.CreatedAt = time.UnixMilli(created)
		out = append(out, c)
	}
	return out, rows.Err()
}

// LatestAtOrBefore returns the newest checkpoint at or before seq.
func (s *CheckpointStore) LatestAtOrBefore(sessionID string, seq int64) (Checkpoint, bool, error) {
	var c Checkpoint
	var created int64
	err := s.db.QueryRow(`SELECT id, session_id, message_id, sequence, path, files, created_at
		FROM session_checkpoints WHERE session_id=? AND sequence<=? ORDER BY sequence DESC LIMIT 1`,
		sessionID, seq).Scan(&c.ID, &c.SessionID, &c.MessageID, &c.Sequence, &c.Path, &c.Files, &created)
	if err == sql.ErrNoRows {
		return Checkpoint{}, false, nil
	}
	if err != nil {
		return Checkpoint{}, false, err
	}
	c.CreatedAt = time.UnixMilli(created)
	return c, true, nil
}
