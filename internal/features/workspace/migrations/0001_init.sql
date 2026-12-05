-- Workspaces and their trust state. Content (files, git) stays on disk; this
-- table only remembers what the user opened and whether they trusted it.
CREATE TABLE IF NOT EXISTS workspaces (
	id          TEXT PRIMARY KEY,
	root        TEXT NOT NULL UNIQUE,
	name        TEXT NOT NULL,
	trusted     INTEGER NOT NULL DEFAULT 0,
	is_git      INTEGER NOT NULL DEFAULT 0,
	branch      TEXT NOT NULL DEFAULT '',
	last_opened INTEGER NOT NULL,
	created_at  INTEGER NOT NULL
);
