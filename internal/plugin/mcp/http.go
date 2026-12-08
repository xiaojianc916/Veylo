package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// httpTransport speaks Streamable HTTP: one POST per message, a JSON or SSE
// response, and an optional session ID the server assigns on initialize.
//
// Server-to-client messages over a separate GET stream are not consumed: a
// server that only pushes events is not useful without tools anyway.
type httpTransport struct {
	url    string
	client *http.Client
	oauth  *OAuthConfig

	mu      sync.Mutex
	session string
	token   oauthToken
	closed  chan struct{}
	once    sync.Once
	// inbox holds response bodies until the client's reader loop takes them.
	inbox chan []byte
}

func newHTTP(rawURL string, oauth *OAuthConfig) *httpTransport {
	return &httpTransport{
		url: rawURL, oauth: oauth,
		client: &http.Client{
			Timeout: 5 * time.Minute,
		},
		closed: make(chan struct{}),
		inbox:  make(chan []byte, 8),
	}
}

// token is the cached bearer token for an OAuth server.
type oauthToken struct {
	value  string
	expiry time.Time
}

// Send posts one message. The client's reader loop is separate, so response
// bodies are queued in the inbox instead of returned.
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
	if t.oauth != nil {
		token, err := t.bearer(ctx, false)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized && t.oauth != nil {
		resp.Body.Close()
		token, terr := t.bearer(ctx, true)
		if terr != nil {
			return terr
		}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(msg))
		if reqErr != nil {
			return reqErr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err = t.client.Do(req)
		if err != nil {
			return err
		}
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

// bearer returns a cached token or asks the token endpoint for one. force
// ignores the cache, which is what a 401 needs.
func (t *httpTransport) bearer(ctx context.Context, force bool) (string, error) {
	t.mu.Lock()
	tok := t.token
	t.mu.Unlock()
	if !force && tok.value != "" && time.Now().Before(tok.expiry.Add(-30*time.Second)) {
		return tok.value, nil
	}
	form := url.Values{}
	form.Set("client_id", t.oauth.ClientID)
	if t.oauth.RefreshToken != "" {
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", t.oauth.RefreshToken)
	} else {
		form.Set("grant_type", "client_credentials")
	}
	if len(t.oauth.Scopes) > 0 {
		form.Set("scope", strings.Join(t.oauth.Scopes, " "))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.oauth.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if t.oauth.ClientSecret != "" {
		req.SetBasicAuth(t.oauth.ClientID, t.oauth.ClientSecret)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("mcp: token request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("mcp: token endpoint HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		AccessToken  string `json:"access_token"`
		ExpiresIn    int    `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("mcp: token endpoint returned no access token")
	}
	expiry := time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)
	if out.ExpiresIn <= 0 {
		expiry = time.Now().Add(time.Hour)
	}
	t.mu.Lock()
	t.token = oauthToken{value: out.AccessToken, expiry: expiry}
	if out.RefreshToken != "" {
		t.oauth.RefreshToken = out.RefreshToken
	}
	t.mu.Unlock()
	return out.AccessToken, nil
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

func (t *httpTransport) deliver(body []byte) {
	select {
	case t.inbox <- body:
	case <-t.closed:
	}
}

func (t *httpTransport) Close() error {
	t.once.Do(func() {
		close(t.closed)
		close(t.inbox)
	})
	return nil
}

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
