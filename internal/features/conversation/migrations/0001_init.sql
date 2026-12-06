-- Thread metadata: ordinary rows, because replaying the agent does not need
-- them. Content lives in session_events. The conv_ prefix avoids the
-- legacy threads table until the old engine is deleted.
CREATE TABLE IF NOT EXISTS threads (
	id         TEXT PRIMARY KEY,
	title      TEXT NOT NULL,
	workspace  TEXT NOT NULL DEFAULT '',
	folder     TEXT NOT NULL DEFAULT '',
	pinned     INTEGER NOT NULL DEFAULT 0,
	archived   INTEGER NOT NULL DEFAULT 0,
	unread     INTEGER NOT NULL DEFAULT 0,
	run_state  TEXT NOT NULL DEFAULT 'idle',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS threads_updated ON threads(updated_at DESC);
CREATE INDEX IF NOT EXISTS threads_workspace ON threads(workspace, updated_at DESC);

-- The single source of truth for session content. Payload versions let old
-- entries be read by newer code without rewriting the log. The agent_ prefix
-- avoids the legacy session_events table until the old engine is deleted.
CREATE TABLE IF NOT EXISTS session_events (
	session TEXT NOT NULL,
	seq     INTEGER NOT NULL,
	type    TEXT NOT NULL,
	v       INTEGER NOT NULL DEFAULT 1,
	turn    TEXT NOT NULL DEFAULT '',
	step    INTEGER NOT NULL DEFAULT 0,
	at      TEXT NOT NULL,
	payload TEXT,
	PRIMARY KEY (session, seq)
);
CREATE INDEX IF NOT EXISTS session_events_type ON session_events(session, type);

-- Rebuildable projection snapshots.
CREATE TABLE IF NOT EXISTS session_snapshots (
	session      TEXT PRIMARY KEY,
	seq          INTEGER NOT NULL,
	proj_version INTEGER NOT NULL,
	data         TEXT NOT NULL
);

-- Streaming drafts, written about once a second, used by crash recovery.
CREATE TABLE IF NOT EXISTS session_drafts (
	session    TEXT PRIMARY KEY,
	step       INTEGER NOT NULL,
	text       TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);
