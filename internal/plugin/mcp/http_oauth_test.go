package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// TestHTTPOAuthRefreshesOn401 proves the transport asks the token endpoint for
// a token, sends it, and retries once with a fresh token when the server
// refuses it.
func TestHTTPOAuthRefreshesOn401(t *testing.T) {
	var tokenCalls int32
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("token form: %v", err)
		}
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "id" {
			t.Errorf("token request = %v", r.Form)
		}
		n := atomic.AddInt32(&tokenCalls, 1)
		token := "t1"
		if n > 1 {
			token = "t2"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": token, "expires_in": 3600})
	}))
	defer tokenServer.Close()

	var mcpCalls int32
	mcpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&mcpCalls, 1)
		if r.Header.Get("Authorization") != "Bearer t2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	defer mcpServer.Close()

	tr := newHTTP(mcpServer.URL, &OAuthConfig{
		TokenURL: tokenServer.URL, ClientID: "id", ClientSecret: "secret",
	})
	defer tr.Close()
	if err := tr.Send(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	body, err := tr.Recv()
	if err != nil {
		t.Fatalf("Recv: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("no response body")
	}
	if tokenCalls != 2 || mcpCalls != 2 {
		t.Fatalf("token calls = %d, mcp calls = %d; want 2 and 2", tokenCalls, mcpCalls)
	}

	// The fresh token is cached: a second message does not hit the token
	// endpoint again.
	if err := tr.Send(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"ping"}`)); err != nil {
		t.Fatalf("second Send: %v", err)
	}
	if _, err := tr.Recv(); err != nil {
		t.Fatalf("second Recv: %v", err)
	}
	if tokenCalls != 2 {
		t.Fatalf("token endpoint called again: %d", tokenCalls)
	}
}
