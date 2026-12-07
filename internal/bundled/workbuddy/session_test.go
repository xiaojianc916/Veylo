package workbuddy

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func readRequestBody(t *testing.T, r *http.Request) string {
	t.Helper()
	var reader io.Reader = r.Body
	if r.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		reader = gz
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func configReply(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"code":0,"data":{"agents":[{"name":"cli","models":["glm-5.3"]}],"models":[{"id":"glm-5.3","name":"GLM-5.3","maxInputTokens":1000000}]}}`))
}

func TestSessionChatTransformsAndTidies(t *testing.T) {
	var sawBody string
	var sawIDs, sawGzip, sawAgent bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/config":
			configReply(w)
		case "/v2/chat/completions":
			sawGzip = r.Header.Get("Content-Encoding") == "gzip"
			sawIDs = r.Header.Get("X-Conversation-ID") != "" && r.Header.Get("X-Conversation-Request-ID") != ""
			sawAgent = r.Header.Get("X-Agent-Type") == "main" && r.Header.Get("User-Agent") == cliAgent()
			sawBody = readRequestBody(t, r)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[],\"reasoning_content\":\"\"},\"finish_reason\":\"\"}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"function\":{\"name\":\"a_b\",\"arguments\":\"{}\"}}]},\"finish_reason\":\"\"}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	sess := NewSession(newClient(server.URL), "salt", "acct", newExtraStore("salt"), Credentials{
		Type: AuthOAuth, Access: "token", UID: "u1", Expires: nowMillis() + 3600_000,
	}, nil)
	body := []byte(`{"model":"glm-5.3","stream":true,"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"a.b","parameters":{"properties":{}}}}]}`)
	result, err := sess.Fetch(context.Background(), body, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	resp := repaired(result.Response, result.Names, result.Scope, newExtraStore("salt"))
	out, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	text := string(out)
	if got := strings.Count(text, "\n\n"); got != 3 {
		t.Fatalf("SSE event separators not preserved: %d blank separators in %q", got, text)
	}
	if !sawGzip || !sawIDs || !sawAgent {
		t.Fatalf("gzip=%v ids=%v agent=%v", sawGzip, sawIDs, sawAgent)
	}
	if !strings.Contains(sawBody, `"role":"system"`) || !strings.Contains(sawBody, `"name":"a_b"`) {
		t.Fatalf("upstream body = %s", sawBody)
	}
	if !strings.Contains(text, `"name":"a.b"`) {
		t.Fatalf("tool name not restored: %s", text)
	}
	if strings.Contains(text, `"tool_calls":[]`) || strings.Contains(text, `"reasoning_content":""`) {
		t.Fatalf("chunks not tidied: %s", text)
	}
	if strings.Contains(text, `"finish_reason":""`) {
		t.Fatalf("finish_reason not tidied: %s", text)
	}
}

func TestSessionRenewsOn401(t *testing.T) {
	calls := 0
	var secondAuth string
	var saved Credentials
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/config":
			configReply(w)
		case "/v2/chat/completions":
			calls++
			_ = readRequestBody(t, r)
			if calls == 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="copilot", error="invalid_token"`)
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"code":401}`))
				return
			}
			secondAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`))
		case "/v2/plugin/auth/token/refresh":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"accessToken":"new","refreshToken":"r2","expiresIn":3600}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	sess := NewSession(newClient(server.URL), "salt", "acct", newExtraStore("salt"), Credentials{
		Type: AuthOAuth, Access: "old", Refresh: "r1", UID: "u1", Expires: nowMillis() + 3600_000,
	}, func(c Credentials) { saved = c })
	result, err := sess.Fetch(context.Background(), []byte(`{"model":"glm-5.3","messages":[{"role":"user","content":"hi"}]}`), "c")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(result.Response.Body)
	result.Response.Body.Close()
	if !result.Renewed {
		t.Fatal("renewed flag is false")
	}
	if secondAuth != "Bearer new" {
		t.Fatalf("second Authorization = %q", secondAuth)
	}
	if saved.Access != "new" {
		t.Fatalf("saved = %+v", saved)
	}
}

func TestProxyEndToEnd(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/config":
			configReply(w)
		case "/v2/chat/completions":
			_ = readRequestBody(t, r)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"\"}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	sess := NewSession(newClient(server.URL), "salt", "acct", newExtraStore("salt"), Credentials{
		Type: AuthOAuth, Access: "token", UID: "u1", Expires: nowMillis() + 3600_000,
	}, nil)
	p, err := StartProxy(ProxyOptions{
		Secret: "secret",
		Accounts: func(string) (ProxyAccounts, error) {
			return ProxyAccounts{Accounts: []ProxyAccount{{ID: "acct", Session: sess}}}, nil
		},
		Models: func() []Model { return staticModels() },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	res, err := http.Post(p.BaseURL+"/chat/completions", "application/json",
		strings.NewReader(`{"model":"glm-5.3","stream":true,"messages":[{"role":"user","content":"hello"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", res.StatusCode, out)
	}
	if !strings.Contains(string(out), `"content":"hi"`) {
		t.Fatalf("body = %s", out)
	}
}

func TestSessionExpiredWhenRefreshRefused(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/config":
			configReply(w)
		case "/v2/chat/completions":
			_ = readRequestBody(t, r)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401}`))
		case "/v2/plugin/auth/token/refresh":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":12153,"msg":"invalid_grant: Invalid refresh token"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	sess := NewSession(newClient(server.URL), "salt", "acct", newExtraStore("salt"), Credentials{
		Type: AuthOAuth, Access: "old", Refresh: "r1", UID: "u1", Expires: nowMillis() + 3600_000,
	}, nil)
	result, err := sess.Fetch(context.Background(), []byte(`{"model":"glm-5.3","messages":[{"role":"user","content":"hi"}]}`), "c")
	if err != nil {
		t.Fatal(err)
	}
	defer result.Response.Body.Close()
	if result.Response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d", result.Response.StatusCode)
	}
	if got := result.Response.Header.Get(signInHeader); got != "expired" {
		t.Fatalf("sign-in header = %q", got)
	}
	var payload map[string]any
	_ = json.NewDecoder(result.Response.Body).Decode(&payload)
	if !strings.Contains(payload["error"].(map[string]any)["message"].(string), "rejected") {
		t.Fatalf("payload = %v", payload)
	}
}
