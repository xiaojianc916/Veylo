-- One row per finished turn. (thread_id, turn_id) is the idempotency key, so
-- replaying an event log or a backfill never double-counts.
CREATE TABLE IF NOT EXISTS usage_records (
	thread_id    TEXT NOT NULL,
	turn_id      TEXT NOT NULL,
	model        TEXT NOT NULL DEFAULT '',
	status       TEXT NOT NULL DEFAULT '',
	input_tokens  INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	cache_read    INTEGER NOT NULL DEFAULT 0,
	cache_write   INTEGER NOT NULL DEFAULT 0,
	cost          REAL NOT NULL DEFAULT 0,
	created_at    INTEGER NOT NULL,
	PRIMARY KEY (thread_id, turn_id)
);
CREATE INDEX IF NOT EXISTS usage_records_created ON usage_records(created_at);
CREATE INDEX IF NOT EXISTS usage_records_model ON usage_records(model);
