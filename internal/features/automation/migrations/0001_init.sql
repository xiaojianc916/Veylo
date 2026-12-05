-- Scheduled jobs. Each run starts a new thread through contract.ThreadStarter;
-- the thread id is not stored, because the job is defined by its prompt and
-- schedule, not by any one conversation.
CREATE TABLE IF NOT EXISTS automation_jobs (
	id               TEXT PRIMARY KEY,
	title            TEXT NOT NULL,
	prompt           TEXT NOT NULL,
	workspace        TEXT NOT NULL DEFAULT '',
	mode             TEXT NOT NULL DEFAULT 'autoedit',
	schedule         TEXT NOT NULL DEFAULT 'interval',
	interval_minutes INTEGER NOT NULL DEFAULT 60,
	daily_time       TEXT NOT NULL DEFAULT '09:00',
	enabled          INTEGER NOT NULL DEFAULT 1,
	last_run_at      INTEGER NOT NULL DEFAULT 0,
	next_run_at      INTEGER NOT NULL DEFAULT 0,
	run_count        INTEGER NOT NULL DEFAULT 0,
	created_at       INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS automation_jobs_due ON automation_jobs(enabled, next_run_at);
