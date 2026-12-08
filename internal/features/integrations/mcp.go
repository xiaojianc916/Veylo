package integrations

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"veylo/internal/base/db"
	"veylo/internal/base/secret"
	"veylo/internal/kit/id"
)

// ValidationError is a refused MCP server definition. The code is stable; the
// management view owns the wording.
type ValidationError struct {
	Code ValidationCode
	Arg  string
}

func (e *ValidationError) Error() string { return "mcp: " + string(e.Code) }

type ValidationCode string

const (
	// ErrServerName means the name failed the [a-z0-9-]{1,24} rule.
	ErrServerName ValidationCode = "server_name"
	// ErrServerCommand means a stdio server has no command.
	ErrServerCommand ValidationCode = "server_command"
	// ErrEnvName means an environment variable name is not a valid identifier.
	ErrEnvName ValidationCode = "env_name"
)

// MCPServer is one configured Model Context Protocol server. The management
// surface edits the configuration; the runtime owns the connection.
type MCPServer struct {
	ID      string
	Name    string
	Command string
	Args    []string
	Env     map[string]string
	// URL names a Streamable HTTP endpoint; Command is empty then.
	URL     string
	Enabled bool
	// Trusted lets the server's annotations narrow its effects. Until the user
	// trusts it they are ignored.
	Trusted bool
	// Consented records that the user accepted the server's first connection.
	// A saved but unconsented server is visible and editable, never connected.
	Consented bool
	// OAuth configures a remote server's token endpoint. The client secret is
	// written to the credential store and only its reference is stored here.
	OAuthTokenURL  string
	OAuthClientID  string
	OAuthScopes    []string
	OAuthSecretRef string
	// OAuthClientSecret is transient form input, never persisted in the row.
	OAuthClientSecret string `json:"-"`
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// ListMCPServers returns every configured server sorted by name.
func (m *Module) ListMCPServers(ctx context.Context) ([]MCPServer, error) {
	rows, err := m.deps.DB.Read().QueryContext(ctx,
		`SELECT id, name, command, args, env, url, trusted, consented, oauth_token_url, oauth_client_id, oauth_scopes, oauth_secret_ref, enabled, created_at, updated_at
		 FROM integration_mcp_servers ORDER BY name`)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []MCPServer
	for rows.Next() {
		server, err := scanMCPServer(rows)
		if err != nil {
			return nil, db.Classify(err)
		}
		out = append(out, server)
	}
	return out, db.Classify(rows.Err())
}

func (m *Module) GetMCPServer(ctx context.Context, serverID string) (MCPServer, error) {
	row := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT id, name, command, args, env, url, trusted, consented, oauth_token_url, oauth_client_id, oauth_scopes, oauth_secret_ref, enabled, created_at, updated_at
		 FROM integration_mcp_servers WHERE id = ?`, serverID)
	server, err := scanMCPServer(row)
	if err != nil {
		return MCPServer{}, db.Classify(err)
	}
	return server, nil
}

// SaveMCPServer creates or updates a server and notifies the runtime. The
// OAuth client secret, when supplied, goes to the credential store and only its
// reference stays in the row.
func (m *Module) SaveMCPServer(ctx context.Context, server MCPServer) (MCPServer, error) {
	if err := validateMCP(server); err != nil {
		return MCPServer{}, err
	}
	now := time.Now()
	creating := server.ID == ""
	if creating {
		server.ID = string(id.New())
	}
	if server.OAuthClientSecret != "" {
		if m.deps.Secrets == nil {
			return MCPServer{}, &ValidationError{Code: ErrServerCommand, Arg: "secrets_unavailable"}
		}
		ref := secretRef(server.ID)
		if err := m.deps.Secrets.Set(ref, []byte(server.OAuthClientSecret)); err != nil {
			return MCPServer{}, err
		}
		server.OAuthSecretRef = ref.String()
		server.OAuthClientSecret = ""
	}
	if creating {
		server.CreatedAt, server.UpdatedAt = now, now
		if err := m.insertMCPServer(ctx, server); err != nil {
			return MCPServer{}, err
		}
	} else {
		existing, err := m.GetMCPServer(ctx, server.ID)
		if err != nil {
			return MCPServer{}, err
		}
		server.CreatedAt, server.UpdatedAt = existing.CreatedAt, now
		if err := m.updateMCPServer(ctx, server); err != nil {
			return MCPServer{}, err
		}
	}
	m.notifyServers(ctx)
	return server, nil
}

func (m *Module) SetMCPEnabled(ctx context.Context, serverID string, enabled bool) error {
	server, err := m.GetMCPServer(ctx, serverID)
	if err != nil {
		return err
	}
	server.Enabled = enabled
	server.UpdatedAt = time.Now()
	if err := m.updateMCPServer(ctx, server); err != nil {
		return err
	}
	m.notifyServers(ctx)
	return nil
}

func (m *Module) DeleteMCPServer(ctx context.Context, serverID string) error {
	if _, err := m.deps.DB.Write().ExecContext(ctx,
		`DELETE FROM integration_mcp_servers WHERE id = ?`, serverID); err != nil {
		return db.Classify(err)
	}
	m.notifyServers(ctx)
	return nil
}

func (m *Module) insertMCPServer(ctx context.Context, server MCPServer) error {
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO integration_mcp_servers
		 (id, name, command, args, env, url, trusted, consented, oauth_token_url, oauth_client_id, oauth_scopes, oauth_secret_ref, enabled, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		server.ID, server.Name, server.Command, argsJSON(server.Args), envJSON(server.Env),
		server.URL, boolInt(server.Trusted), boolInt(server.Consented),
		server.OAuthTokenURL, server.OAuthClientID, scopesJSON(server.OAuthScopes), server.OAuthSecretRef,
		boolInt(server.Enabled), server.CreatedAt.Unix(), server.UpdatedAt.Unix())
	return db.Classify(err)
}

func (m *Module) updateMCPServer(ctx context.Context, server MCPServer) error {
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE integration_mcp_servers
		 SET name = ?, command = ?, args = ?, env = ?, url = ?, trusted = ?, consented = ?,
		     oauth_token_url = ?, oauth_client_id = ?, oauth_scopes = ?, oauth_secret_ref = ?,
		     enabled = ?, updated_at = ?
		 WHERE id = ?`,
		server.Name, server.Command, argsJSON(server.Args), envJSON(server.Env),
		server.URL, boolInt(server.Trusted), boolInt(server.Consented),
		server.OAuthTokenURL, server.OAuthClientID, scopesJSON(server.OAuthScopes), server.OAuthSecretRef,
		boolInt(server.Enabled), server.UpdatedAt.Unix(), server.ID)
	return db.Classify(err)
}

type scanner interface{ Scan(dest ...any) error }

func scanMCPServer(s scanner) (MCPServer, error) {
	var server MCPServer
	var args, env string
	var trusted, consented, enabled int
	var scopes string
	var created, updated int64
	if err := s.Scan(&server.ID, &server.Name, &server.Command, &args, &env,
		&server.URL, &trusted, &consented,
		&server.OAuthTokenURL, &server.OAuthClientID, &scopes, &server.OAuthSecretRef,
		&enabled, &created, &updated); err != nil {
		return MCPServer{}, err
	}
	server.Args = decodeArgs(args)
	server.Env = decodeEnv(env)
	server.Trusted = trusted != 0
	server.Consented = consented != 0
	server.OAuthScopes = decodeArgs(scopes)
	server.Enabled = enabled != 0
	server.CreatedAt = time.Unix(created, 0)
	server.UpdatedAt = time.Unix(updated, 0)
	return server, nil
}

func validateMCP(server MCPServer) error {
	if !validServerName(server.Name) {
		return &ValidationError{Code: ErrServerName}
	}
	if strings.TrimSpace(server.Command) == "" && strings.TrimSpace(server.URL) == "" {
		return &ValidationError{Code: ErrServerCommand}
	}
	if server.URL != "" && !(strings.HasPrefix(server.URL, "http://") || strings.HasPrefix(server.URL, "https://")) {
		return &ValidationError{Code: ErrServerCommand, Arg: "url"}
	}
	if server.OAuthTokenURL != "" {
		if !strings.HasPrefix(server.OAuthTokenURL, "http://") && !strings.HasPrefix(server.OAuthTokenURL, "https://") {
			return &ValidationError{Code: ErrServerCommand, Arg: "oauth_token_url"}
		}
		if strings.TrimSpace(server.OAuthClientID) == "" {
			return &ValidationError{Code: ErrServerCommand, Arg: "oauth_client_id"}
		}
	}
	for key := range server.Env {
		if strings.TrimSpace(key) == "" || strings.ContainsAny(key, "= \t") {
			return &ValidationError{Code: ErrEnvName, Arg: key}
		}
	}
	return nil
}

// validServerName enforces the naming rule that keeps tool prefixes stable.
func validServerName(name string) bool {
	if len(name) < 1 || len(name) > 24 {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return false
	}
	return true
}

func (m *Module) notifyServers(ctx context.Context) {
	if m.deps.OnServersChanged == nil {
		return
	}
	list, err := m.ListMCPServers(ctx)
	if err != nil {
		return
	}
	m.deps.OnServersChanged(list)
}

func argsJSON(args []string) string {
	if args == nil {
		args = []string{}
	}
	data, _ := json.Marshal(args)
	return string(data)
}

func envJSON(env map[string]string) string {
	if env == nil {
		env = map[string]string{}
	}
	data, _ := json.Marshal(env)
	return string(data)
}

func decodeArgs(raw string) []string {
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func decodeEnv(raw string) map[string]string {
	out := map[string]string{}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetMCPTrusted records whether a server's annotations may narrow effects. The
// runtime re-reads the configuration through the same notification path.
func (m *Module) SetMCPTrusted(ctx context.Context, serverID string, trusted bool) error {
	server, err := m.GetMCPServer(ctx, serverID)
	if err != nil {
		return err
	}
	server.Trusted = trusted
	server.UpdatedAt = time.Now()
	if err := m.updateMCPServer(ctx, server); err != nil {
		return err
	}
	m.notifyServers(ctx)
	return nil
}

// SetMCPConsent records the first-connection consent. Until it is set, the
// server is configured and visible but never connects.
func (m *Module) SetMCPConsent(ctx context.Context, serverID string, consented bool) error {
	server, err := m.GetMCPServer(ctx, serverID)
	if err != nil {
		return err
	}
	server.Consented = consented
	server.UpdatedAt = time.Now()
	if err := m.updateMCPServer(ctx, server); err != nil {
		return err
	}
	m.notifyServers(ctx)
	return nil
}

func scopesJSON(scopes []string) string {
	raw, _ := json.Marshal(scopes)
	return string(raw)
}

func secretRef(serverID string) secret.Ref {
	return secret.Ref{Owner: "mcp", Name: serverID}
}
