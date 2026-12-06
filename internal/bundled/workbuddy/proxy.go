package workbuddy

// The local OpenAI-compatible endpoint. It only ever forwards chat requests
// to WorkBuddy; the path carries a per-process secret so no other local
// process can spend the accounts' credits by guessing the port.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// ProxyAccount is one signed-in account handed to the proxy.
type ProxyAccount struct {
	ID      string
	Session *Session
}

// ProxyAccounts is the list the service offers for one request. An empty list
// with RestingUntil says "all accounts are cooling down", which is a 429 and
// not a sign-in failure.
type ProxyAccounts struct {
	Accounts     []ProxyAccount
	RestingUntil int64
}

// ProxyOptions configures the local server.
type ProxyOptions struct {
	Secret string
	// Accounts is called once per chat request. session is the conversation
	// identifier (x-conversation-id, or derived from the first user message).
	Accounts func(session string) (ProxyAccounts, error)
	Models   func() []Model

	OnAccountFailure  func(accountID string, failure Failure)
	OnAccountRenewed  func(accountID string)
	OnAccountAnswered func(accountID, session string)
	Log               func(message string, data map[string]any)
	// Upstream is the WorkBuddy base URL. Empty means the production site.
	Upstream string
	// Extras is the reasoning-signature store shared with the service.
	Extras *extraStore
}

// Proxy is a running local endpoint.
type Proxy struct {
	Port    int
	BaseURL string
	Secret  string

	server   *http.Server
	listener net.Listener
}

const (
	signInHeader = "X-Magpie-Sign-In"
	maxProxyBody = 64 << 20
)

// privateHeaderNames are response headers that must not cross the proxy.
func privateHeaderNames() []string {
	return []string{
		"Set-Cookie", "WWW-Authenticate", "Proxy-Authenticate", "Cache-Control",
		"Expires", "Pragma", "Location", "Content-Encoding", "Content-Length",
		"Transfer-Encoding", "X-Magpie-Sign-In",
	}
}

// StartProxy listens on 127.0.0.1 with a random port.
func StartProxy(opts ProxyOptions) (*Proxy, error) {
	if opts.Log == nil {
		opts.Log = func(string, map[string]any) {}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &Proxy{
		Port:    ln.Addr().(*net.TCPAddr).Port,
		Secret:  opts.Secret,
		BaseURL: fmt.Sprintf("http://127.0.0.1:%d/p/%s/v1", ln.Addr().(*net.TCPAddr).Port, opts.Secret),
	}
	upstream := opts.Upstream
	if upstream == "" {
		upstream = defaultSiteAPI
	}
	extras := opts.Extras
	if extras == nil {
		extras = newExtraStore(opts.Secret)
	}
	handler := &proxyHandler{opts: opts, prefix: "/p/" + opts.Secret + "/v1", upstream: upstream + "/v2/chat/completions", extras: extras}
	p.server = &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		// No idle timeout: model thinking can leave an SSE connection silent
		// for minutes while the upstream connection is still healthy.
		IdleTimeout: 0,
		ErrorLog:    nil,
	}
	p.listener = ln
	go func() {
		_ = p.server.Serve(ln)
	}()
	return p, nil
}

// Stop closes the listener without cutting in-flight streams abruptly.
func (p *Proxy) Stop() {
	if p == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = p.server.Shutdown(ctx)
}

type proxyHandler struct {
	opts     ProxyOptions
	prefix   string
	upstream string
	extras   *extraStore
}

func (h *proxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A panic must not reach the net/http HTML error page: its body carries
	// the request URL, and the URL carries this process's secret.
	defer func() {
		if recovered := recover(); recovered != nil {
			h.opts.Log("WorkBuddy proxy internal error", map[string]any{"error": fmt.Sprint(recovered)})
			writeFailure(w, http.StatusInternalServerError, "WorkBuddy proxy internal error", "proxy_failed", 0)
		}
	}()
	path := r.URL.Path
	switch {
	case path == h.prefix+"/health":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case path == h.prefix+"/models":
		list := make([]any, 0)
		if h.opts.Models != nil {
			for _, m := range h.opts.Models() {
				list = append(list, map[string]any{"id": m.ID, "object": "model", "owned_by": "workbuddy"})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": list})
	case strings.HasPrefix(path, h.prefix+"/images/"):
		writeFailure(w, http.StatusBadRequest, "The WorkBuddy proxy serves chat completions only, not images", "images_not_supported", 0)
	case path != h.prefix+"/chat/completions":
		writeFailure(w, http.StatusNotFound, "not found", "not_found", 0)
	default:
		h.chat(w, r)
	}
}

func (h *proxyHandler) chat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeFailure(w, http.StatusMethodNotAllowed, "method not allowed", "method_not_allowed", 0)
		return
	}
	if r.ContentLength > maxProxyBody {
		writeFailure(w, http.StatusRequestEntityTooLarge, "request body too large", "body_too_large", 0)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxProxyBody+1))
	if err != nil {
		writeFailure(w, http.StatusBadRequest, "cannot read the request body", "invalid_body", 0)
		return
	}
	if len(body) == 0 {
		writeFailure(w, http.StatusBadRequest, "request body is empty", "invalid_body", 0)
		return
	}
	if len(body) > maxProxyBody {
		writeFailure(w, http.StatusRequestEntityTooLarge, "request body too large", "body_too_large", 0)
		return
	}
	session := sessionKeyOf(r, body)
	handed, err := h.opts.Accounts(session)
	if err != nil {
		h.opts.Log("reading WorkBuddy accounts failed", map[string]any{"error": err.Error()})
		writeFailure(w, http.StatusInternalServerError, "WorkBuddy account state is unavailable", "accounts_unavailable", 0)
		return
	}
	if len(handed.Accounts) == 0 {
		if handed.RestingUntil > 0 {
			seconds := int((handed.RestingUntil - nowMillis()) / 1000)
			if seconds < 1 {
				seconds = 1
			}
			minutes := (seconds + 59) / 60
			writeFailure(w, http.StatusTooManyRequests,
				fmt.Sprintf("every WorkBuddy account is cooling down; the earliest recovers in %d min", minutes),
				"all_accounts_resting", seconds)
			return
		}
		writeFailure(w, http.StatusUnauthorized, "no WorkBuddy account is signed in", "not_signed_in", 0)
		return
	}
	h.sendToAccounts(w, r, handed.Accounts, body, session)
}

type attempt struct {
	done    *http.Response
	resp    *http.Response
	reason  string
	failure *Failure
	renewed bool
}

func (h *proxyHandler) sendToAccounts(w http.ResponseWriter, r *http.Request, accounts []ProxyAccount, body []byte, session string) {
	reason := "WorkBuddy has no available account"
	for i, account := range accounts {
		if r.Context().Err() != nil {
			writeFailure(w, 499, "the client cancelled the request", "request_cancelled", 0)
			return
		}
		result, err := h.ask(r.Context(), account, body, session)
		if err != nil {
			h.opts.Log("WorkBuddy upstream request failed", map[string]any{"account": account.ID, "error": err.Error()})
			if i == len(accounts)-1 {
				writeFailure(w, http.StatusBadGateway, "WorkBuddy upstream did not answer", "upstream_unavailable", 0)
				return
			}
			continue
		}
		if result.done != nil {
			res := result.done
			if h.opts.OnAccountAnswered != nil {
				h.opts.OnAccountAnswered(account.ID, session)
			}
			if result.renewed && h.opts.OnAccountRenewed != nil {
				h.opts.OnAccountRenewed(account.ID)
			}
			writeResponse(w, res)
			return
		}
		reason = result.reason
		if result.failure != nil && result.failure.Kind != FailModelState && h.opts.OnAccountFailure != nil {
			h.opts.OnAccountFailure(account.ID, *result.failure)
		}
		if result.failure != nil && result.failure.Kind == FailRestricted {
			// Risk control matched the request itself; sending it to another
			// account would restrict that one too (magpie 2f726b1f9).
			writeResponse(w, result.resp)
			return
		}
		if i == len(accounts)-1 {
			writeResponse(w, result.resp)
			return
		}
		if result.resp != nil && result.resp.Body != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(result.resp.Body, 1<<16))
			result.resp.Body.Close()
		}
	}
	writeFailure(w, http.StatusBadGateway, reason, "upstream_unavailable", 0)
}

func (h *proxyHandler) ask(ctx context.Context, account ProxyAccount, body []byte, session string) (attempt, error) {
	result, err := account.Session.Fetch(ctx, body, session)
	if err != nil {
		return attempt{}, err
	}
	said := result.Response.Header.Get(signInHeader)
	res := passThrough(result.Response)
	if res.StatusCode < 400 {
		return attempt{done: repaired(res, result.Names, result.Scope, h.extras), renewed: result.Renewed}, nil
	}
	judged, failure := judgeFailure(res, modelOfBody(body), said)
	if failure == nil {
		return attempt{resp: judged}, nil
	}
	return attempt{
		resp: judged, reason: "WorkBuddy has no available account", failure: failure, renewed: result.Renewed,
	}, nil
}

// passThrough strips headers the next hop must decide for itself, and the
// plugin's private sign-in marker.
func passThrough(res *http.Response) *http.Response {
	clean := res.Header.Clone()
	for _, name := range privateHeaderNames() {
		clean.Del(name)
	}
	return &http.Response{
		Status: res.Status, StatusCode: res.StatusCode, Header: clean,
		Body: res.Body, Request: res.Request,
	}
}

// judgeFailure reads an error body once, classifies it, and rebuilds the
// response so the read body can still be relayed.
func judgeFailure(res *http.Response, model, said string) (*http.Response, *Failure) {
	declared := res.ContentLength
	if declared > maxErrorBytes {
		return res, nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxErrorBytes))
	res.Body.Close()
	if err != nil {
		return failureResponse(http.StatusBadGateway, "cannot read the WorkBuddy upstream response", "upstream_unavailable", 0, ""), nil
	}
	rebuilt := &http.Response{
		Status: res.Status, StatusCode: res.StatusCode, Header: res.Header.Clone(),
		Body: io.NopCloser(bytes.NewReader(body)), Request: res.Request,
	}
	failure := classify(res.StatusCode, body, model)
	if failure == nil {
		return rebuilt, nil
	}
	if failure.Kind == FailSignIn {
		switch said {
		case "expired", "kept", "renewed":
			failure.SignIn = said
		}
	}
	return rebuilt, failure
}

func sessionKeyOf(r *http.Request, body []byte) string {
	if s := strings.TrimSpace(r.Header.Get("X-Conversation-Id")); s != "" {
		return s
	}
	var chat map[string]any
	if json.Unmarshal(body, &chat) != nil {
		return ""
	}
	msgs, _ := chat["messages"].([]any)
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m == nil || m["role"] != "user" {
			continue
		}
		sig := signatureParts(m["content"])
		if len(sig) > 0 {
			sum := sha256Hex(strings.Join(sig, "\x00"))
			return sum[:32]
		}
	}
	return ""
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func failureResponse(status int, message, code string, retryAfterSeconds int, signIn string) *http.Response {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	if retryAfterSeconds > 0 {
		h.Set("Retry-After", fmt.Sprint(retryAfterSeconds))
	}
	if signIn != "" {
		h.Set(signInHeader, signIn)
	}
	payload, _ := json.Marshal(map[string]any{
		"error": map[string]any{"message": message, "type": "invalid_request_error", "code": code},
	})
	return &http.Response{
		Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), StatusCode: status,
		Header: h, Body: io.NopCloser(bytes.NewReader(payload)),
	}
}

func writeFailure(w http.ResponseWriter, status int, message, code string, retryAfterSeconds int) {
	for k, vs := range failureResponse(status, message, code, retryAfterSeconds, "").Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(status)
	payload, _ := json.Marshal(map[string]any{
		"error": map[string]any{"message": message, "type": "invalid_request_error", "code": code},
	})
	_, _ = w.Write(payload)
}

func writeResponse(w http.ResponseWriter, res *http.Response) {
	for k, vs := range res.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	if res.Body != nil {
		defer res.Body.Close()
		_, _ = io.Copy(w, res.Body)
	}
}
