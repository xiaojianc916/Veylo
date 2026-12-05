-- Automation threads carry their permission mode and whether approvals are
-- answered by a person. Existing rows keep the interactive defaults.
ALTER TABLE conv_threads ADD COLUMN mode TEXT NOT NULL DEFAULT 'ask';
ALTER TABLE conv_threads ADD COLUMN headless INTEGER NOT NULL DEFAULT 0;
