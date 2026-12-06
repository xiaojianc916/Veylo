package mcp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// httpTransport speaks Streamable HTTP: one POST per message, a JSON or SSE
// response, and an optional session ID the server assigns on initialize.
//
// Server-to-client messages over a separate GET stream are not consumed: this
// client handles request/response and the notifications that arrive on the
// response stream, which covers tools, prompts and resources. A server that
// only pushes events is not useful without tools anyway.
type httpTransport struct {
	url    string
	client *http.Client

	mu      sync.Mutex
	session string
	closed  chan struct{}
	once    sync.Once
	// inbox holds response bodies until the client's reader loop takes them.
	inbox chan []byte
}

// newHTTP returns a transport for one server URL.
func newHTTP(url string) *httpTransport {
	return &httpTransport{
		url: url,
		client: &http.Client{
			Timeout: 5 * time.Minute,
		},
		closed: make(chan struct{}),
		inbox:  make(chan []byte, 8),
	}
}

// Send posts one message and returns the JSON-RPC bodies in the response.
// Because the client's reader loop is separate, the bodies are queued.
func (t *httpTransport) Send(ctx context.Context, msg []byte) error {
	select {
	case <-t.closed:
		return fmt.Errorf("mcp: connection closed")
	default:
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(msg))
	if err != nil {
		return err
	}
	t.mu.Lock()
	session := t.session
	t.mu.Unlock()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if id := resp.Header.Get("Mcp-Session-Id"); id != "" {
		t.mu.Lock()
		t.session = id
		t.mu.Unlock()
	}
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("mcp: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	ctype := resp.Header.Get("Content-Type")
	if strings.HasPrefix(ctype, "text/event-stream") {
		for _, data := range readSSE(bufio.NewReader(resp.Body)) {
			t.deliver(data)
		}
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(body)) > 0 {
		t.deliver(body)
	}
	return nil
}

// Recv returns the next queued message; HTTP has no push stream, so it blocks
// until Close, which the reader loop turns into a connection-closed error.
func (t *httpTransport) Recv() ([]byte, error) {
	msg, ok := <-t.inbox
	if !ok {
		return nil, io.EOF
	}
	return msg, nil
}

// deliver queues one response body for the reader loop.
func (t *httpTransport) deliver(body []byte) {
	select {
	case t.inbox <- body:
	case <-t.closed:
	}
}

// Close closes the transport.
func (t *httpTransport) Close() error {
	t.once.Do(func() {
		close(t.closed)
		close(t.inbox)
	})
	return nil
}

// readSSE returns the data payloads of one event stream.
func readSSE(r *bufio.Reader) [][]byte {
	var out [][]byte
	var data []byte
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			line = bytes.TrimRight(line, "\r\n")
			if len(line) == 0 {
				if len(data) > 0 {
					out = append(out, data)
					data = nil
				}
			} else if bytes.HasPrefix(line, []byte("data:")) {
				chunk := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
				data = append(data, chunk...)
			}
		}
		if err != nil {
			if len(data) > 0 {
				out = append(out, data)
			}
			return out
		}
	}
}
