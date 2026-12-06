-- One-time imports of pre-refactor data. The name is the marker key.
CREATE TABLE conv_imports (
    name        TEXT PRIMARY KEY,
    imported_at INTEGER NOT NULL
);
