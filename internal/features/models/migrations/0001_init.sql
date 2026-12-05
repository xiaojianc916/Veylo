-- Model profiles and role mapping. Credentials are references only; the key
-- lives in the credential store (secret://model/<profile-id>).
CREATE TABLE IF NOT EXISTS model_profiles (
	id               TEXT PRIMARY KEY,
	name             TEXT NOT NULL,
	family           TEXT NOT NULL,
	base_url         TEXT NOT NULL DEFAULT '',
	model            TEXT NOT NULL,
	context_window   INTEGER NOT NULL DEFAULT 0,
	max_output       INTEGER NOT NULL DEFAULT 4096,
	temperature      REAL NOT NULL DEFAULT 0.7,
	caps             TEXT NOT NULL DEFAULT '{}',
	pricing          TEXT NOT NULL DEFAULT '{}',
	reasoning_levels TEXT NOT NULL DEFAULT '[]',
	default_reasoning TEXT NOT NULL DEFAULT '',
	secret_ref       TEXT NOT NULL DEFAULT '',
	created_at       INTEGER NOT NULL,
	updated_at       INTEGER NOT NULL
);

-- main, fast, compact, subagent. The main role is the active profile.
CREATE TABLE IF NOT EXISTS model_roles (
	role       TEXT PRIMARY KEY,
	profile_id TEXT NOT NULL
);
