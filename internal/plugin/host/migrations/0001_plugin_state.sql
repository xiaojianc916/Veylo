-- Plugin state and private storage. A plugin's key-value store is namespaced by
-- its ID, so uninstalling a plugin can delete exactly its rows.
CREATE TABLE IF NOT EXISTS plugin_state (
	plugin_id  TEXT PRIMARY KEY,
	enabled    INTEGER NOT NULL DEFAULT 1,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS plugin_kv (
	plugin_id  TEXT NOT NULL,
	key        TEXT NOT NULL,
	value      TEXT NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (plugin_id, key)
);
