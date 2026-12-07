-- A server connects only after the user consents once. Saving the form is not
-- consent: it is the moment the endpoint and its tool surface are shown.
ALTER TABLE integration_mcp_servers ADD COLUMN consented INTEGER NOT NULL DEFAULT 0;
