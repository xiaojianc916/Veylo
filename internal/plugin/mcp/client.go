// Package mcp is the Model Context Protocol client: it starts servers, speaks
// JSON-RPC over stdio or Streamable HTTP, and exposes their tools, prompts and
// resources. Tools become agent tools through the same contract plugins use.
// A server is supervised: it starts on demand, restarts with a backoff after a
// crash, and reports its health.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ProtocolVersion is the MCP revision this client implements.
const ProtocolVersion = "2025-06-18"

// CallTimeout bounds one JSON-RPC request.
const CallTimeout = 60 * time.Second

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("%s (code %d)", e.Message, e.Code) }

type transport interface {
	Send(ctx context.Context, msg []byte) error
	Recv() ([]byte, error)
	Close() error
}

type Client struct {
	name      string
	transport transport

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan rpcMessage

	// onNotify is called for server notifications, on the reader goroutine.
	onNotify func(method string, params json.RawMessage)
	// onRequest answers a server-initiated request such as ping.
	onRequest func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error)

	// elicit answers an elicitation while a tool call is in flight. It is set
	// by the tool adapter, because only that call knows which session waits.
	elicitMu sync.Mutex
	elicit   func(ctx context.Context, server string, params json.RawMessage) (json.RawMessage, error)

	readErr chan error
	closed  chan struct{}
	once    sync.Once
}

func newClient(name string, t transport) *Client {
	c := &Client{
		name: name, transport: t, pending: map[int64]chan rpcMessage{},
		readErr: make(chan error, 1), closed: make(chan struct{}),
	}
	go c.readLoop()
	return c
}

func (c *Client) readLoop() {
	for {
		raw, err := c.transport.Recv()
		if err != nil {
			c.fail(err)
			return
		}
		var msg rpcMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		if msg.ID == nil {
			if msg.Method != "" && c.onNotify != nil {
				c.onNotify(msg.Method, msg.Params)
			}
			continue
		}
		if msg.Method != "" {
			// A server-initiated request: handle it and answer with the same ID.
			go c.handleRequest(*msg.ID, msg.Method, msg.Params)
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[*msg.ID]
		if ok {
			delete(c.pending, *msg.ID)
		}
		c.mu.Unlock()
		if ok {
			select {
			case ch <- msg:
			default:
			}
		}
	}
}

// handleRequest handles one server request and sends its response. An
// elicitation goes to the tool call that set an elicitor; everything else goes
// to the manager's handler. A request without a handler is answered with
// "method not found", as JSON-RPC requires.
func (c *Client) handleRequest(id int64, method string, params json.RawMessage) {
	msg := rpcMessage{JSONRPC: "2.0", ID: &id}
	var result json.RawMessage
	var err error
	if method == "elicitation/create" {
		c.elicitMu.Lock()
		fn := c.elicit
		c.elicitMu.Unlock()
		if fn == nil {
			result, err = json.RawMessage(`{"action":"decline"}`), nil
		} else {
			result, err = fn(context.Background(), c.name, params)
		}
	} else if c.onRequest == nil {
		err = fmt.Errorf("method not found: %s", method)
	} else {
		result, err = c.onRequest(context.Background(), method, params)
	}
	switch {
	case err != nil && c.onRequest == nil && method != "elicitation/create" && strings.Contains(err.Error(), "method not found"):
		msg.Error = &rpcError{Code: -32601, Message: err.Error()}
	case err != nil:
		msg.Error = &rpcError{Code: -32603, Message: err.Error()}
	default:
		msg.Result = result
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return
	}
	_ = c.transport.Send(context.Background(), body)
}

func (c *Client) fail(err error) {
	c.once.Do(func() {
		close(c.closed)
		c.transport.Close()
		select {
		case c.readErr <- err:
		default:
		}
	})
}

// SetElicitor installs the handler an elicitation during a tool call uses.
func (c *Client) SetElicitor(fn func(ctx context.Context, server string, params json.RawMessage) (json.RawMessage, error)) {
	c.elicitMu.Lock()
	c.elicit = fn
	c.elicitMu.Unlock()
}

func (c *Client) ClearElicitor() {
	c.elicitMu.Lock()
	c.elicit = nil
	c.elicitMu.Unlock()
}

func (c *Client) Close() error {
	c.once.Do(func() {
		close(c.closed)
		c.transport.Close()
	})
	return nil
}

func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	var raw json.RawMessage
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		raw = data
	}
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan rpcMessage, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	body, err := json.Marshal(rpcMessage{JSONRPC: "2.0", ID: &id, Method: method, Params: raw})
	if err != nil {
		return nil, err
	}
	if err := c.transport.Send(ctx, body); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case msg := <-ch:
		if msg.Error != nil {
			return nil, msg.Error
		}
		return msg.Result, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	case <-c.closed:
		return nil, fmt.Errorf("mcp %s: connection closed", c.name)
	}
}

func (c *Client) notify(ctx context.Context, method string, params any) error {
	var raw json.RawMessage
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return err
		}
		raw = data
	}
	body, err := json.Marshal(rpcMessage{JSONRPC: "2.0", Method: method, Params: raw})
	if err != nil {
		return err
	}
	return c.transport.Send(ctx, body)
}

func (c *Client) initialize(ctx context.Context) (ServerInfo, error) {
	raw, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "Veylo", "version": "2.0.0"},
	})
	if err != nil {
		return ServerInfo{}, err
	}
	var res struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
		Capabilities json.RawMessage `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return ServerInfo{}, err
	}
	if err := c.notify(ctx, "notifications/initialized", nil); err != nil {
		return ServerInfo{}, err
	}
	return ServerInfo{
		Name: res.ServerInfo.Name, Version: res.ServerInfo.Version,
		Protocol: res.ProtocolVersion, Capabilities: res.Capabilities,
	}, nil
}

type ServerInfo struct {
	Name         string
	Version      string
	Protocol     string
	Capabilities json.RawMessage
}

type ToolDef struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations struct {
		ReadOnlyHint    bool `json:"readOnlyHint"`
		DestructiveHint bool `json:"destructiveHint"`
	} `json:"annotations"`
}

func (c *Client) ListTools(ctx context.Context) ([]ToolDef, error) {
	var out []ToolDef
	cursor := ""
	for {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := c.call(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools      []ToolDef `json:"tools"`
			NextCursor string    `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Tools...)
		if page.NextCursor == "" {
			return out, nil
		}
		cursor = page.NextCursor
	}
}

func (c *Client) CallTool(ctx context.Context, name string, args json.RawMessage) (ToolResult, error) {
	raw, err := c.call(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return ToolResult{}, err
	}
	var res ToolResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return ToolResult{}, err
	}
	return res, nil
}

type ToolResult struct {
	Content []ContentBlock `json:"content"`
	IsError bool           `json:"isError"`
}

type ContentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
}

func (r ToolResult) Text() string {
	out := ""
	for _, block := range r.Content {
		if block.Type != "text" {
			continue
		}
		if out != "" {
			out += "\n"
		}
		out += block.Text
	}
	return out
}

type PromptDef struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	Arguments   json.RawMessage `json:"arguments,omitempty"`
}

func (c *Client) ListPrompts(ctx context.Context) ([]PromptDef, error) {
	raw, err := c.call(ctx, "prompts/list", nil)
	if err != nil {
		return nil, err
	}
	var page struct {
		Prompts []PromptDef `json:"prompts"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	return page.Prompts, nil
}

func (c *Client) GetPrompt(ctx context.Context, name string, args map[string]string) ([]ContentBlock, error) {
	raw, err := c.call(ctx, "prompts/get", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return nil, err
	}
	var res struct {
		Messages []struct {
			Content ContentBlock `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	out := make([]ContentBlock, 0, len(res.Messages))
	for _, m := range res.Messages {
		out = append(out, m.Content)
	}
	return out, nil
}

type ResourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MIMEType    string `json:"mimeType,omitempty"`
}

func (c *Client) ListResources(ctx context.Context) ([]ResourceDef, error) {
	raw, err := c.call(ctx, "resources/list", nil)
	if err != nil {
		return nil, err
	}
	var page struct {
		Resources []ResourceDef `json:"resources"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	return page.Resources, nil
}

func (c *Client) ReadResource(ctx context.Context, uri string) (string, error) {
	raw, err := c.call(ctx, "resources/read", map[string]any{"uri": uri})
	if err != nil {
		return "", err
	}
	var res struct {
		Contents []struct {
			Text string `json:"text"`
			Blob string `json:"blob"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	out := ""
	for _, content := range res.Contents {
		if content.Text != "" {
			if out != "" {
				out += "\n"
			}
			out += content.Text
		}
	}
	return out, nil
}
