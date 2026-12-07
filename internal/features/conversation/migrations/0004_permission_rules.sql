-- Permission rules the user manages. Rules are configuration, not session
-- history: they are read for every decision and edited in place, so an ordinary
-- table (not the event log) is the right shape. Session-scoped rows are deleted
-- with their thread; user rows have empty session and workspace.
CREATE TABLE IF NOT EXISTS permission_rules (
	id         TEXT PRIMARY KEY,
	session    TEXT NOT NULL DEFAULT '',
	workspace  TEXT NOT NULL DEFAULT '',
	scope      TEXT NOT NULL,
	text       TEXT NOT NULL,
	action     TEXT NOT NULL,
	dialect    TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS permission_rules_lookup
	ON permission_rules(scope, session, workspace);
