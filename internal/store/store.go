// Package store persists Poietica's facts in SQLite. All repositories share
// one connection so that writes are serialized; the app is a single-user
// desktop process, and simplicity beats pooling here.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when a uniqueness rule would be broken.
var ErrConflict = errors.New("conflict")

// Store is the database handle.
type Store struct {
	db   *sql.DB
	path string
}

// Open opens (and migrates) the database at path.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	s := &Store{db: db, path: path}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	return s, nil
}

// Path returns the database file path.
func (s *Store) Path() string { return s.path }

// DB exposes the underlying handle so sibling packages can own their own
// tables without importing every repository. The app is single-process and
// the pool is one connection, so this stays serialized.
func (s *Store) DB() *sql.DB { return s.db }

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

const schemaVersion = 1

var migrations = []string{
	// 1: initial schema.
	`
CREATE TABLE IF NOT EXISTS threads (
	id            TEXT PRIMARY KEY,
	title         TEXT NOT NULL,
	workspace     TEXT NOT NULL DEFAULT '',
	profile_id    TEXT NOT NULL DEFAULT '',
	approval_mode TEXT NOT NULL DEFAULT 'build',
	mode          TEXT NOT NULL DEFAULT 'chat',
	goal          TEXT NOT NULL DEFAULT '',
	pinned        INTEGER NOT NULL DEFAULT 0,
	archived      INTEGER NOT NULL DEFAULT 0,
	parent_id     TEXT NOT NULL DEFAULT '',
	created_at    INTEGER NOT NULL,
	updated_at    INTEGER NOT NULL,
	message_count INTEGER NOT NULL DEFAULT 0,
	preview       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS threads_updated ON threads(updated_at DESC);
CREATE INDEX IF NOT EXISTS threads_workspace ON threads(workspace, updated_at DESC);

CREATE TABLE IF NOT EXISTS messages (
	id         TEXT PRIMARY KEY,
	thread_id  TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
	seq        INTEGER NOT NULL,
	role       TEXT NOT NULL,
	parts      TEXT NOT NULL,
	status     TEXT NOT NULL,
	model      TEXT NOT NULL DEFAULT '',
	input_tokens  INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS messages_thread_seq ON messages(thread_id, seq);

CREATE TABLE IF NOT EXISTS profiles (
	id          TEXT PRIMARY KEY,
	name        TEXT NOT NULL,
	kind        TEXT NOT NULL,
	base_url    TEXT NOT NULL DEFAULT '',
	model       TEXT NOT NULL DEFAULT '',
	api_key     TEXT NOT NULL DEFAULT '',
	max_tokens  INTEGER NOT NULL DEFAULT 4096,
	temperature REAL NOT NULL DEFAULT 0.7,
	created_at  INTEGER NOT NULL,
	updated_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS runs (
	id         TEXT PRIMARY KEY,
	thread_id  TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
	status     TEXT NOT NULL,
	error      TEXT NOT NULL DEFAULT '',
	steps      INTEGER NOT NULL DEFAULT 0,
	input_tokens  INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	started_at INTEGER NOT NULL,
	ended_at   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS runs_thread ON runs(thread_id, started_at DESC);

CREATE TABLE IF NOT EXISTS approvals (
	id           TEXT PRIMARY KEY,
	run_id       TEXT NOT NULL,
	thread_id    TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
	tool_call_id TEXT NOT NULL,
	tool_name    TEXT NOT NULL,
	arguments    TEXT NOT NULL DEFAULT '',
	safety       TEXT NOT NULL DEFAULT '',
	status       TEXT NOT NULL,
	note         TEXT NOT NULL DEFAULT '',
	created_at   INTEGER NOT NULL,
	resolved_at  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS approvals_pending ON approvals(thread_id, status);

CREATE TABLE IF NOT EXISTS usage (
	id         TEXT PRIMARY KEY,
	thread_id  TEXT NOT NULL DEFAULT '',
	run_id     TEXT NOT NULL DEFAULT '',
	profile_id TEXT NOT NULL DEFAULT '',
	model      TEXT NOT NULL DEFAULT '',
	input_tokens  INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS usage_created ON usage(created_at);

CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS plugin_state (
	plugin_id TEXT NOT NULL,
	key       TEXT NOT NULL,
	value     TEXT NOT NULL,
	PRIMARY KEY (plugin_id, key)
);

CREATE TABLE IF NOT EXISTS plugin_records (
	plugin_id TEXT PRIMARY KEY,
	enabled   INTEGER NOT NULL DEFAULT 1,
	updated_at INTEGER NOT NULL
);
`,
	// 2: scheduled automations.
	`
CREATE TABLE IF NOT EXISTS automations (
	id               TEXT PRIMARY KEY,
	title            TEXT NOT NULL,
	prompt           TEXT NOT NULL,
	workspace        TEXT NOT NULL DEFAULT '',
	profile_id       TEXT NOT NULL DEFAULT '',
	approval_mode    TEXT NOT NULL DEFAULT 'build',
	mode             TEXT NOT NULL DEFAULT 'chat',
	enabled          INTEGER NOT NULL DEFAULT 1,
	schedule         TEXT NOT NULL DEFAULT 'interval',
	interval_minutes INTEGER NOT NULL DEFAULT 60,
	daily_time       TEXT NOT NULL DEFAULT '09:00',
	last_run_at      INTEGER NOT NULL DEFAULT 0,
	next_run_at      INTEGER NOT NULL DEFAULT 0,
	run_count        INTEGER NOT NULL DEFAULT 0,
	created_at       INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS automations_next ON automations(enabled, next_run_at);
`,
	// 3: side threads (dock-local conversations that never join the sidebar).
	`
ALTER TABLE threads ADD COLUMN side INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS threads_side ON threads(side, updated_at DESC);
`,
	// 4: event-sourced agent runtime. The session event log is the append-only
	// source of truth for turn/tool/permission/compact/subagent facts; the
	// messages table stays the materialized conversation the UI renders.
	`
CREATE TABLE IF NOT EXISTS session_events (
	id         TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	turn_id    TEXT NOT NULL DEFAULT '',
	type       TEXT NOT NULL,
	timestamp  INTEGER NOT NULL,
	trace_id   TEXT NOT NULL DEFAULT '',
	sequence   INTEGER NOT NULL,
	payload    TEXT NOT NULL DEFAULT '',
	visibility TEXT NOT NULL DEFAULT '',
	source     TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS session_events_seq ON session_events(session_id, sequence);
CREATE INDEX IF NOT EXISTS session_events_turn ON session_events(turn_id);

CREATE TABLE IF NOT EXISTS session_checkpoints (
	id         TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	message_id TEXT NOT NULL DEFAULT '',
	sequence   INTEGER NOT NULL DEFAULT 0,
	path       TEXT NOT NULL DEFAULT '',
	files      INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS session_checkpoints_session ON session_checkpoints(session_id, sequence);

CREATE TABLE IF NOT EXISTS permission_rules (
	id         TEXT PRIMARY KEY,
	scope      TEXT NOT NULL,
	project    TEXT NOT NULL DEFAULT '',
	tool       TEXT NOT NULL DEFAULT '',
	pattern    TEXT NOT NULL DEFAULT '',
	decision   TEXT NOT NULL,
	reason     TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS permission_rules_lookup ON permission_rules(scope, project, tool);

CREATE TABLE IF NOT EXISTS runtime_tasks (
	id          TEXT PRIMARY KEY,
	parent_thread TEXT NOT NULL,
	kind        TEXT NOT NULL,
	status      TEXT NOT NULL,
	title       TEXT NOT NULL DEFAULT '',
	output_path TEXT NOT NULL DEFAULT '',
	error       TEXT NOT NULL DEFAULT '',
	started_at  INTEGER NOT NULL,
	ended_at    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS runtime_tasks_parent ON runtime_tasks(parent_thread, started_at);

CREATE TABLE IF NOT EXISTS session_meta (
	session_id TEXT PRIMARY KEY,
	mode       TEXT NOT NULL DEFAULT '',
	prompt_snapshot TEXT NOT NULL DEFAULT '',
	read_state TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL DEFAULT 0
);
`,
	// 5: reasoning levels. Profiles carry the levels their provider reports
	// (and the default one), threads carry the level picked in the composer.
	`
ALTER TABLE profiles ADD COLUMN efforts TEXT NOT NULL DEFAULT '[]';
ALTER TABLE profiles ADD COLUMN default_effort TEXT NOT NULL DEFAULT '';
ALTER TABLE threads ADD COLUMN effort TEXT NOT NULL DEFAULT '';
`,
}

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
