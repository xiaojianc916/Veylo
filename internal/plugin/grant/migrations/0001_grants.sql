-- One row per consent. A plugin's approval covers exactly this permission set
-- at exactly this version; an update that adds a permission needs new consent
-- before the new version may run.
CREATE TABLE IF NOT EXISTS plugin_grants (
	plugin_id   TEXT PRIMARY KEY,
	version     TEXT NOT NULL,
	permissions TEXT NOT NULL, -- JSON array of permission strings
	granted_at  INTEGER NOT NULL
);
