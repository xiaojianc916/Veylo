package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/tool"
)

// Default backoff for a server that keeps failing.
const (
	defaultRetryBase = time.Second
	defaultRetryMax  = 30 * time.Second
)

// Config describes one server. The sources are the user store, a trusted
// workspace's .veylo/mcp.json and plugin manifests.
type Config struct {
	Name    string
	Command string
	Args    []string
	Env     map[string]string
	URL     string
	// Dir is the working directory a stdio server starts in.
	Dir     string
	Enabled bool
	// Trusted adopts the server's annotations; an untrusted server's
	// read-only hints are ignored.
	Trusted bool
	Source  string
}

// Status is one server's live state for the management page.
type Status struct {
	Name      string
	Source    string
	Connected bool
	Tools     int
	Error     string
	UpdatedAt time.Time
	Info      ServerInfo
}

// Options configure a Manager.
type Options struct {
	// Tools is the registry MCP tools are added to.
	Tools *tool.Registry
	// Logger receives server diagnostics.
	Logger *slog.Logger
	// Workspace returns the active workspace root.
	Workspace func() string
	// OnChanged runs after the tool set changes.
	OnChanged func()
	// Elicit asks the user a question a server raised. Nil declines.
	Elicit func(ctx context.Context, server string, params json.RawMessage) (map[string]any, error)
	// RetryBase and RetryMax bound the restart backoff.
	RetryBase time.Duration
	RetryMax  time.Duration
}

// Manager supervises every configured server.
type Manager struct {
	opts Options

	mu      sync.Mutex
	servers map[string]*server
	order   []string

	ctx    context.Context
	cancel context.CancelFunc
}

// server is one supervised connection.
type server struct {
	cfg Config
	// conn serializes connection attempts, so two callers cannot start two
	// processes for one server.
	conn sync.Mutex

	mu       sync.Mutex
	client   *Client
	info     ServerInfo
	status   Status
	failures int
	toolIDs  []tool.ID
}

// New returns a manager. Start begins connecting the enabled servers.
func New(o Options) *Manager {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.RetryBase <= 0 {
		o.RetryBase = defaultRetryBase
	}
	if o.RetryMax <= 0 {
		o.RetryMax = defaultRetryMax
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{opts: o, servers: map[string]*server{}, ctx: ctx, cancel: cancel}
}

// Start connects every enabled server in the background and keeps retrying the
// ones that fail. It never blocks the caller.
func (m *Manager) Start() {
	m.mu.Lock()
	names := append([]string(nil), m.order...)
	m.mu.Unlock()
	for _, name := range names {
		m.ensureAsync(name)
	}
}

// Close stops every server and removes its tools.
func (m *Manager) Close() {
	m.cancel()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.servers {
		m.stopLocked(s)
	}
	m.servers = map[string]*server{}
	m.order = nil
}

// SetServers reconciles the configuration. A removed or changed server is
// stopped; a new enabled one starts in the background.
func (m *Manager) SetServers(list []Config) {
	m.mu.Lock()
	seen := map[string]bool{}
	for _, cfg := range list {
		if strings.TrimSpace(cfg.Name) == "" {
			continue
		}
		seen[cfg.Name] = true
		existing, ok := m.servers[cfg.Name]
		if !ok {
			s := &server{cfg: cfg, status: Status{Name: cfg.Name, Source: cfg.Source, UpdatedAt: time.Now()}}
			m.servers[cfg.Name] = s
			m.order = append(m.order, cfg.Name)
			if cfg.Enabled {
				go m.connectLoop(s)
			}
			continue
		}
		if !sameConfig(existing.cfg, cfg) {
			m.stopLocked(existing)
			existing.cfg = cfg
			existing.status.Source = cfg.Source
			if cfg.Enabled {
				go m.connectLoop(existing)
			}
		}
	}
	var kept []string
	for _, name := range m.order {
		if seen[name] {
			kept = append(kept, name)
			continue
		}
		m.stopLocked(m.servers[name])
		delete(m.servers, name)
	}
	m.order = kept
	m.mu.Unlock()
	m.changed()
}

// Statuses returns the live state by server name.
func (m *Manager) Statuses() map[string]Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]Status{}
	for name, s := range m.servers {
		s.mu.Lock()
		out[name] = s.status
		s.mu.Unlock()
	}
	return out
}

// Servers returns the configuration, sorted by name.
func (m *Manager) Servers() []Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Config, 0, len(m.order))
	for _, name := range m.order {
		out = append(out, m.servers[name].cfg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Connect forces one server to (re)connect now.
func (m *Manager) Connect(ctx context.Context, name string) error {
	m.mu.Lock()
	s, ok := m.servers[name]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("mcp: no server %q", name)
	}
	return m.connect(ctx, s)
}

// changed notifies the shell that the tool set moved.
func (m *Manager) changed() {
	if m.opts.OnChanged != nil {
		m.opts.OnChanged()
	}
}

// sameConfig compares two configurations, including the env map.
func sameConfig(a, b Config) bool {
	if a.Name != b.Name || a.Command != b.Command || a.URL != b.URL ||
		a.Dir != b.Dir || a.Enabled != b.Enabled || a.Source != b.Source ||
		a.Trusted != b.Trusted || len(a.Args) != len(b.Args) || len(a.Env) != len(b.Env) {
		return false
	}
	for i := range a.Args {
		if a.Args[i] != b.Args[i] {
			return false
		}
	}
	for k, v := range a.Env {
		if b.Env[k] != v {
			return false
		}
	}
	return true
}

// connect establishes one connection and lists its tools.
func (m *Manager) connect(ctx context.Context, s *server) error {
	s.conn.Lock()
	defer s.conn.Unlock()
	s.mu.Lock()
	existing := s.client
	s.mu.Unlock()
	if existing != nil {
		return nil
	}
	cfg := s.cfg
	var (
		c   *Client
		err error
	)
	if cfg.URL != "" {
		c = newClient(cfg.Name, newHTTP(cfg.URL))
	} else if cfg.Command != "" {
		var t *stdioTransport
		t, err = newStdio(m.ctx, cfg.Name, cfg.Command, cfg.Args, cfg.Env, cfg.Dir, m.opts.Logger)
		if err == nil {
			c = newClient(cfg.Name, t)
		}
	} else {
		err = fmt.Errorf("mcp %s: neither command nor url", cfg.Name)
	}
	if err != nil {
		m.recordFailure(s, err)
		return err
	}
	c.onNotify = func(method string, params json.RawMessage) {
		if method == "notifications/tools/list_changed" {
			m.opts.Logger.Info("mcp tool list changed", "server", cfg.Name)
			go func() { _ = m.refresh(cfg.Name) }()
		}
	}
	c.onRequest = m.requestHandler(cfg.Name)

	callCtx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	info, err := c.initialize(callCtx)
	if err != nil {
		c.Close()
		m.recordFailure(s, err)
		return err
	}
	tools, err := c.ListTools(callCtx)
	if err != nil {
		c.Close()
		m.recordFailure(s, err)
		return err
	}
	s.mu.Lock()
	s.client = c
	s.info = info
	s.status.Connected = true
	s.status.Error = ""
	s.status.Info = info
	s.status.UpdatedAt = time.Now()
	s.failures = 0
	s.mu.Unlock()
	m.registerTools(s, tools)
	s.mu.Lock()
	s.status.Tools = len(tools)
	s.mu.Unlock()
	m.opts.Logger.Info("mcp server connected", "server", cfg.Name, "tools", len(tools))
	m.changed()
	return nil
}

// requestHandler answers server-initiated requests: ping and elicitation.
func (m *Manager) requestHandler(name string) func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case "ping":
			return json.RawMessage(`{}`), nil
		case "elicitation/create":
			if m.opts.Elicit == nil {
				return json.RawMessage(`{"action":"decline"}`), nil
			}
			content, err := m.opts.Elicit(ctx, name, params)
			if err != nil {
				return json.RawMessage(`{"action":"cancel"}`), nil
			}
			out, err := json.Marshal(map[string]any{"action": "accept", "content": content})
			return out, err
		}
		return nil, fmt.Errorf("unsupported request %s", method)
	}
}

// connectLoop retries a server with a backoff until it connects or the manager
// closes.
func (m *Manager) connectLoop(s *server) {
	backoff := m.opts.RetryBase
	for {
		err := m.connect(m.ctx, s)
		if err == nil {
			return
		}
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > m.opts.RetryMax {
			backoff = m.opts.RetryMax
		}
	}
}

// ensureAsync makes sure a server has a connection attempt in flight.
func (m *Manager) ensureAsync(name string) {
	m.mu.Lock()
	s, ok := m.servers[name]
	m.mu.Unlock()
	if !ok || !s.cfg.Enabled {
		return
	}
	go m.connectLoop(s)
}

// ensureConnected returns a live client, connecting or restarting as needed.
func (m *Manager) ensureConnected(ctx context.Context, name string) (*Client, error) {
	m.mu.Lock()
	s, ok := m.servers[name]
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("mcp: no server %q", name)
	}
	s.mu.Lock()
	c := s.client
	s.mu.Unlock()
	if c != nil {
		return c, nil
	}
	if err := m.connect(ctx, s); err != nil {
		return nil, err
	}
	s.mu.Lock()
	c = s.client
	s.mu.Unlock()
	if c == nil {
		return nil, fmt.Errorf("mcp %s: not connected", name)
	}
	return c, nil
}

// refresh re-lists a server's tools.
func (m *Manager) refresh(name string) error {
	m.mu.Lock()
	s, ok := m.servers[name]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
	defer cancel()
	c, err := m.ensureConnected(ctx, name)
	if err != nil {
		return err
	}
	tools, err := c.ListTools(ctx)
	if err != nil {
		m.dropConnection(s, err)
		return err
	}
	m.registerTools(s, tools)
	s.mu.Lock()
	s.status.Tools = len(tools)
	s.status.UpdatedAt = time.Now()
	s.mu.Unlock()
	m.changed()
	return nil
}

// dropConnection forgets a broken client so the next call reconnects.
func (m *Manager) dropConnection(s *server, err error) {
	s.mu.Lock()
	c := s.client
	s.client = nil
	s.status.Connected = false
	s.status.Error = err.Error()
	s.status.UpdatedAt = time.Now()
	s.mu.Unlock()
	if c != nil {
		c.Close()
	}
}

// recordFailure stores a connection error and its status.
func (m *Manager) recordFailure(s *server, err error) {
	s.mu.Lock()
	s.failures++
	s.status.Connected = false
	s.status.Error = err.Error()
	s.status.UpdatedAt = time.Now()
	s.mu.Unlock()
	m.opts.Logger.Warn("mcp server failed", "server", s.cfg.Name, "err", err)
}

// stopLocked closes a server and removes its tools. The manager lock is held.
func (m *Manager) stopLocked(s *server) {
	s.mu.Lock()
	c := s.client
	s.client = nil
	s.status.Connected = false
	ids := append([]tool.ID(nil), s.toolIDs...)
	s.toolIDs = nil
	s.mu.Unlock()
	if c != nil {
		c.Close()
	}
	if m.opts.Tools != nil {
		for _, id := range ids {
			m.opts.Tools.Remove(id)
		}
	}
}

// registerTools reconciles one server's tool adapters.
func (m *Manager) registerTools(s *server, defs []ToolDef) {
	if m.opts.Tools == nil {
		return
	}
	wanted := map[tool.ID]ToolDef{}
	for _, def := range defs {
		wanted[ToolID(s.cfg.Name, def.Name)] = def
	}
	s.mu.Lock()
	old := append([]tool.ID(nil), s.toolIDs...)
	s.mu.Unlock()
	keep := map[tool.ID]bool{}
	for id, def := range wanted {
		keep[id] = true
		if _, ok := m.opts.Tools.Get(id); ok {
			continue
		}
		adapter, err := newMCPTool(m, s, def)
		if err != nil {
			m.opts.Logger.Warn("mcp tool rejected", "server", s.cfg.Name, "tool", def.Name, "err", err)
			continue
		}
		if err := m.opts.Tools.Add(adapter); err != nil {
			continue
		}
	}
	for _, id := range old {
		if !keep[id] {
			m.opts.Tools.Remove(id)
		}
	}
	s.mu.Lock()
	s.toolIDs = s.toolIDs[:0]
	for id := range wanted {
		s.toolIDs = append(s.toolIDs, id)
	}
	sort.Slice(s.toolIDs, func(i, j int) bool { return s.toolIDs[i] < s.toolIDs[j] })
	s.mu.Unlock()
}

// Prompts returns the prompts of connected servers, for the composer's slash
// commands.
func (m *Manager) Prompts() []Prompt {
	m.mu.Lock()
	names := append([]string(nil), m.order...)
	m.mu.Unlock()
	var out []Prompt
	for _, name := range names {
		m.mu.Lock()
		s := m.servers[name]
		m.mu.Unlock()
		s.mu.Lock()
		c := s.client
		connected := s.status.Connected
		s.mu.Unlock()
		if c == nil || !connected {
			continue
		}
		ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
		defs, err := c.ListPrompts(ctx)
		cancel()
		if err != nil {
			continue
		}
		for _, def := range defs {
			out = append(out, Prompt{Server: name, Name: def.Name, Title: def.Title, Description: def.Description})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Server != out[j].Server {
			return out[i].Server < out[j].Server
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Prompt is one slash command a server offers.
type Prompt struct {
	Server      string
	Name        string
	Title       string
	Description string
}

// ExpandPrompt fetches one prompt's text.
func (m *Manager) ExpandPrompt(ctx context.Context, serverName, prompt string, args map[string]string) (string, error) {
	m.mu.Lock()
	s, ok := m.servers[serverName]
	m.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("mcp: no server %q", serverName)
	}
	s.mu.Lock()
	c := s.client
	s.mu.Unlock()
	if c == nil {
		return "", fmt.Errorf("mcp %s: not connected", serverName)
	}
	blocks, err := c.GetPrompt(ctx, prompt, args)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, block := range blocks {
		if block.Type == "text" && block.Text != "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(block.Text)
		}
	}
	return b.String(), nil
}

// Resources returns the resources of connected servers, for the composer's
// @ mentions.
func (m *Manager) Resources() []Resource {
	m.mu.Lock()
	names := append([]string(nil), m.order...)
	m.mu.Unlock()
	var out []Resource
	for _, name := range names {
		m.mu.Lock()
		s := m.servers[name]
		m.mu.Unlock()
		s.mu.Lock()
		c := s.client
		connected := s.status.Connected
		s.mu.Unlock()
		if c == nil || !connected {
			continue
		}
		ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
		defs, err := c.ListResources(ctx)
		cancel()
		if err != nil {
			continue
		}
		for _, def := range defs {
			out = append(out, Resource{Server: name, URI: def.URI, Name: def.Name, Description: def.Description})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].URI < out[j].URI })
	return out
}

// Resource is one @-mention candidate.
type Resource struct {
	Server      string
	URI         string
	Name        string
	Description string
}

// ReadResource reads one resource.
func (m *Manager) ReadResource(ctx context.Context, serverName, uri string) (string, error) {
	m.mu.Lock()
	s, ok := m.servers[serverName]
	m.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("mcp: no server %q", serverName)
	}
	c, err := m.ensureConnected(ctx, serverName)
	if err != nil {
		return "", err
	}
	_ = s
	return c.ReadResource(ctx, uri)
}
