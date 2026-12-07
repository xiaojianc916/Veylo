-- A server may be remote: URL names a Streamable HTTP endpoint instead of a
-- stdio command. Trusted records that the user accepted the server's tool
-- annotations; before that, read-only and destructive hints are ignored.
ALTER TABLE integration_mcp_servers ADD COLUMN url TEXT NOT NULL DEFAULT '';
ALTER TABLE integration_mcp_servers ADD COLUMN trusted INTEGER NOT NULL DEFAULT 0;
