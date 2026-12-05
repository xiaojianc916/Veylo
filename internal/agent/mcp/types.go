// Package mcp connects external Model Context Protocol servers over stdio and
// exposes their tools through the same tool registry as built-ins. It mirrors
// ZCode's MCP manager: lifecycle, status, tool discovery, and namespaced tool
// names (`mcp__<server>__<tool>`).
package mcp

import (
	"context"
	"encoding/json"
	"time"
)

// ServerConfig describes one MCP server.
type ServerConfig struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Enabled bool              `json:"enabled"`
}

// ToolInfo is an MCP tool declaration.
type ToolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// ServerStatus is the manager's view of a server.
type ServerStatus struct {
	Name      string    `json:"name"`
	Connected bool      `json:"connected"`
	Tools     int       `json:"tools"`
	Error     string    `json:"error,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ClientPort is the transport boundary. The stdio client implements it; tests
// use a fake.
type ClientPort interface {
	Initialize(ctx context.Context) error
	ListTools(ctx context.Context) ([]ToolInfo, error)
	CallTool(ctx context.Context, name string, args json.RawMessage) (string, error)
	Close() error
}

// Factory builds a client for a server config.
type Factory func(ServerConfig) (ClientPort, error)
