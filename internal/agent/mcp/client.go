package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

const protocolVersion = "2024-11-05"

// StdioClient speaks newline-delimited JSON-RPC over a child process.
type StdioClient struct {
	cfg    ServerConfig
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader

	mu      sync.Mutex
	nextID  int
	pending map[int]chan rpcResponse
	closed  chan struct{}
	once    sync.Once
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int            `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
	Method  string          `json:"method,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// NewStdioClient starts the server process.
func NewStdioClient(cfg ServerConfig) (ClientPort, error) {
	if cfg.Command == "" {
		return nil, errors.New("mcp server has no command")
	}
	cmd := exec.Command(cfg.Command, cfg.Args...)
	cmd.Env = os.Environ()
	for k, v := range cfg.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start mcp server %s: %w", cfg.Name, err)
	}
	c := &StdioClient{
		cfg: cfg, cmd: cmd, stdin: stdin, stdout: bufio.NewReader(stdout),
		pending: map[int]chan rpcResponse{}, closed: make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *StdioClient) readLoop() {
	for {
		line, err := c.stdout.ReadBytes('\n')
		if err != nil {
			c.closeWithError(err)
			return
		}
		if len(line) == 0 {
			continue
		}
		var resp rpcResponse
		if err := json.Unmarshal(line, &resp); err != nil {
			continue
		}
		if resp.ID == nil {
			continue // notification
		}
		c.mu.Lock()
		ch := c.pending[*resp.ID]
		delete(c.pending, *resp.ID)
		c.mu.Unlock()
		if ch != nil {
			select {
			case ch <- resp:
			default:
			}
		}
	}
}

func (c *StdioClient) closeWithError(err error) {
	c.once.Do(func() {
		close(c.closed)
		c.mu.Lock()
		for id, ch := range c.pending {
			ch <- rpcResponse{ID: &id, Error: &rpcError{Code: -32000, Message: err.Error()}}
			delete(c.pending, id)
		}
		c.mu.Unlock()
	})
}

// Initialize performs the MCP handshake.
func (c *StdioClient) Initialize(ctx context.Context) error {
	var out json.RawMessage
	err := c.request(ctx, "initialize", map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "poietica", "version": "1.0"},
	}, &out)
	if err != nil {
		return err
	}
	return c.notify("notifications/initialized", nil)
}

// ListTools returns the server's tools.
func (c *StdioClient) ListTools(ctx context.Context) ([]ToolInfo, error) {
	var out struct {
		Tools []ToolInfo `json:"tools"`
	}
	if err := c.request(ctx, "tools/list", map[string]any{}, &out); err != nil {
		return nil, err
	}
	return out.Tools, nil
}

// CallTool invokes one tool and returns its text content.
func (c *StdioClient) CallTool(ctx context.Context, name string, args json.RawMessage) (string, error) {
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	var input any
	if err := json.Unmarshal(args, &input); err != nil {
		return "", err
	}
	if err := c.request(ctx, "tools/call", map[string]any{"name": name, "arguments": input}, &out); err != nil {
		return "", err
	}
	var text string
	for _, part := range out.Content {
		if part.Type == "text" && part.Text != "" {
			if text != "" {
				text += "\n"
			}
			text += part.Text
		}
	}
	if out.IsError {
		if text == "" {
			text = "MCP tool returned an error"
		}
		return text, errors.New(text)
	}
	return text, nil
}

// Close terminates the server.
func (c *StdioClient) Close() error {
	c.closeWithError(errors.New("client closed"))
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	return nil
}

func (c *StdioClient) notify(method string, params any) error {
	raw, err := json.Marshal(rpcRequest{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	c.mu.Lock()
	_, err = c.stdin.Write(raw)
	c.mu.Unlock()
	return err
}

func (c *StdioClient) request(ctx context.Context, method string, params any, out any) error {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan rpcResponse, 1)
	c.pending[id] = ch
	raw, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err == nil {
		raw = append(raw, '\n')
		_, err = c.stdin.Write(raw)
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case resp := <-ch:
		if resp.Error != nil {
			return fmt.Errorf("mcp %s: %s", method, resp.Error.Message)
		}
		if out != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	case <-c.closed:
		return errors.New("mcp server closed")
	case <-time.After(60 * time.Second):
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("mcp %s timed out", method)
	}
}
