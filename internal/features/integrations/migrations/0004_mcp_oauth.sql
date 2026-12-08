-- Remote servers may authorize with OAuth. The client secret is never stored
-- here: secret_ref names a credential-store entry.
ALTER TABLE integration_mcp_servers ADD COLUMN oauth_token_url TEXT NOT NULL DEFAULT '';
ALTER TABLE integration_mcp_servers ADD COLUMN oauth_client_id TEXT NOT NULL DEFAULT '';
ALTER TABLE integration_mcp_servers ADD COLUMN oauth_scopes TEXT NOT NULL DEFAULT '[]';
ALTER TABLE integration_mcp_servers ADD COLUMN oauth_secret_ref TEXT NOT NULL DEFAULT '';
