package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"poietica/internal/domain"
	"poietica/internal/tools"
)

type serverState struct {
	cfg    ServerConfig
	client ClientPort
	status ServerStatus
	tools  []ToolInfo
}

// Manager owns MCP server connections and their tool registrations.
type Manager struct {
	mu       sync.Mutex
	servers  map[string]*serverState
	order    []string
	registry *tools.Registry
	factory  Factory
}

// NewManager builds a manager. The default factory starts stdio servers.
func NewManager(registry *tools.Registry) *Manager {
	return &Manager{
		servers: map[string]*serverState{}, registry: registry,
		factory: func(cfg ServerConfig) (ClientPort, error) { return NewStdioClient(cfg) },
	}
}

// SetFactory replaces the transport factory, for tests.
func (m *Manager) SetFactory(f Factory) {
	m.mu.Lock()
	m.factory = f
	m.mu.Unlock()
}

// Add registers a server config without connecting.
func (m *Manager) Add(cfg ServerConfig) {
	if strings.TrimSpace(cfg.Name) == "" {
		return
	}
	if cfg.Enabled == false {
		cfg.Enabled = true
	}
	m.mu.Lock()
	if _, exists := m.servers[cfg.Name]; !exists {
		m.order = append(m.order, cfg.Name)
	}
	m.servers[cfg.Name] = &serverState{cfg: cfg, status: ServerStatus{Name: cfg.Name, UpdatedAt: time.Now()}}
	m.mu.Unlock()
}

// Connect starts a server and registers its tools.
func (m *Manager) Connect(ctx context.Context, name string) error {
	m.mu.Lock()
	st := m.servers[name]
	factory := m.factory
	m.mu.Unlock()
	if st == nil {
		return fmt.Errorf("unknown mcp server %q", name)
	}
	if st.client != nil {
		return nil
	}
	client, err := factory(st.cfg)
	if err != nil {
		m.setStatus(name, false, 0, err)
		return err
	}
	if err := client.Initialize(ctx); err != nil {
		client.Close()
		m.setStatus(name, false, 0, err)
		return err
	}
	list, err := client.ListTools(ctx)
	if err != nil {
		client.Close()
		m.setStatus(name, false, 0, err)
		return err
	}
	m.mu.Lock()
	st.client = client
	st.tools = list
	m.mu.Unlock()
	m.setStatus(name, true, len(list), nil)
	return m.registerTools(name, list, client)
}

// ConnectAll connects every enabled server, returning per-server errors.
func (m *Manager) ConnectAll(ctx context.Context) map[string]error {
	m.mu.Lock()
	names := append([]string(nil), m.order...)
	m.mu.Unlock()
	out := map[string]error{}
	for _, name := range names {
		if err := m.Connect(ctx, name); err != nil {
			out[name] = err
		}
	}
	return out
}

// Disconnect closes a server and removes its tools.
func (m *Manager) Disconnect(name string) {
	m.mu.Lock()
	st := m.servers[name]
	if st == nil {
		m.mu.Unlock()
		return
	}
	client := st.client
	st.client = nil
	st.tools = nil
	m.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	if m.registry != nil {
		m.registry.RemoveSource("mcp:" + name)
	}
	m.setStatus(name, false, 0, nil)
}

// Reset closes every server, removes its tools and forgets its config, so a
// configuration reload cannot leave stale servers behind.
func (m *Manager) Reset() {
	m.mu.Lock()
	names := append([]string(nil), m.order...)
	clients := make([]ClientPort, 0, len(m.servers))
	for _, st := range m.servers {
		if st.client != nil {
			clients = append(clients, st.client)
		}
	}
	m.servers = map[string]*serverState{}
	m.order = nil
	m.mu.Unlock()
	for _, client := range clients {
		_ = client.Close()
	}
	if m.registry != nil {
		for _, name := range names {
			m.registry.RemoveSource("mcp:" + name)
		}
	}
}

// Close disconnects everything.
func (m *Manager) Close() {
	m.mu.Lock()
	names := append([]string(nil), m.order...)
	m.mu.Unlock()
	for _, name := range names {
		m.Disconnect(name)
	}
}

// Status returns server statuses sorted by name.
func (m *Manager) Status() []ServerStatus {
	m.mu.Lock()
	out := make([]ServerStatus, 0, len(m.servers))
	for _, st := range m.servers {
		out = append(out, st.status)
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Call invokes a namespaced tool.
func (m *Manager) Call(ctx context.Context, fullName string, args json.RawMessage) (string, error) {
	server, tool, ok := splitName(fullName)
	if !ok {
		return "", fmt.Errorf("not an mcp tool name: %s", fullName)
	}
	m.mu.Lock()
	st := m.servers[server]
	m.mu.Unlock()
	if st == nil || st.client == nil {
		return "", fmt.Errorf("mcp server %q is not connected", server)
	}
	return st.client.CallTool(ctx, tool, args)
}

func (m *Manager) registerTools(server string, list []ToolInfo, client ClientPort) error {
	if m.registry == nil {
		return nil
	}
	m.registry.RemoveSource("mcp:" + server)
	for _, info := range list {
		toolName := info.Name
		schema := info.InputSchema
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		m.registry.Add(tools.Tool{
			Name:        "mcp__" + server + "__" + toolName,
			Description: info.Description,
			Parameters:  schema,
			Safety:      domain.SafetyWrite,
			ReadOnly:    false,
			SideEffect:  "network",
			Permission:  "plugin",
			Risk:        "medium",
			Source:      "mcp:" + server,
			Timeout:     120 * time.Second,
			Run: func(ctx context.Context, args json.RawMessage, _ tools.Env) (string, error) {
				return client.CallTool(ctx, toolName, args)
			},
		})
	}
	return nil
}

func (m *Manager) setStatus(name string, connected bool, count int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.servers[name]
	if st == nil {
		return
	}
	st.status.Name = name
	st.status.Connected = connected
	st.status.Tools = count
	st.status.UpdatedAt = time.Now()
	if err != nil {
		st.status.Error = err.Error()
	} else {
		st.status.Error = ""
	}
}

func splitName(full string) (server, tool string, ok bool) {
	parts := strings.SplitN(full, "__", 3)
	if len(parts) != 3 || parts[0] != "mcp" || parts[1] == "" || parts[2] == "" {
		return "", "", false
	}
	return parts[1], parts[2], true
}
