-- Sessions are an append-only tree, not a list: parent names the entry an
-- event continues from, and zero means "the entry before it". That default is
-- what makes every log written before branches existed read as one chain, so no
-- data is rewritten.
ALTER TABLE session_events ADD COLUMN parent INTEGER NOT NULL DEFAULT 0;
