-- When the user last opened a thread. The sidebar orders by activity, but the
-- open time is separate from updated_at: opening a thread does not change its
-- content, and the list still sorts by when it last changed.
ALTER TABLE threads ADD COLUMN last_opened_at INTEGER NOT NULL DEFAULT 0;
