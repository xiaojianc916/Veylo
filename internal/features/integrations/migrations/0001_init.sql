-- MCP servers configured by the user. The plugin host will consume these in
-- P5; until then the composition root mirrors them to the legacy engine.
CREATE TABLE integration_mcp_servers (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    command     TEXT NOT NULL,
    args        TEXT NOT NULL DEFAULT '[]',
    env         TEXT NOT NULL DEFAULT '{}',
    enabled     INTEGER NOT NULL DEFAULT 1,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

-- Per-path enable state for discovered skills. A missing row means enabled, so
-- new skills work without an import step.
CREATE TABLE integration_skill_state (
    path        TEXT PRIMARY KEY,
    enabled     INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);
