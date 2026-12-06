package host

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"veylo/internal/plugin/manifest"
	sdk "veylo/sdk/api"
)

// Limits on what a host function may move in or out.
const (
	maxReadFile  = 2 << 20
	maxWriteFile = 4 << 20
	maxHTTPBody  = 4 << 20
	maxLogLine   = 4 << 10
	httpTimeout  = 20 * time.Second
)

// Handle implements wasm.Host. Every call is checked against the manifest's
// permissions here, at the point of use: the manifest's list is the consent
// surface, and nothing else may widen it.
func (h *Host) Handle(ctx context.Context, id, fn string, req []byte) ([]byte, error) {
	e, ok := h.lookup(id)
	if !ok {
		return nil, fmt.Errorf("plugin %s is not installed", id)
	}
	man := e.man
	switch fn {
	case sdk.HostLog:
		var in sdk.LogRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		h.log(id, in)
		return []byte("{}"), nil
	case sdk.HostKVGet:
		if !man.Allows(sdk.PermStorage) {
			return nil, denied(fn, sdk.PermStorage)
		}
		var in sdk.KVGetRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		value, found, err := h.kv.get(ctx, id, in.Key)
		if err != nil {
			return nil, err
		}
		return json.Marshal(sdk.KVGetResult{Value: value, Found: found})
	case sdk.HostKVSet:
		if !man.Allows(sdk.PermStorage) {
			return nil, denied(fn, sdk.PermStorage)
		}
		var in sdk.KVSetRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		if len(in.Value) > maxWriteFile {
			return nil, fmt.Errorf("%s: value exceeds %d bytes", fn, maxWriteFile)
		}
		if err := h.kv.set(ctx, id, in.Key, in.Value); err != nil {
			return nil, err
		}
		return []byte("{}"), nil
	case sdk.HostKVDelete:
		if !man.Allows(sdk.PermStorage) {
			return nil, denied(fn, sdk.PermStorage)
		}
		var in sdk.KVDeleteRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		return []byte("{}"), h.kv.del(ctx, id, in.Key)
	case sdk.HostKVList:
		if !man.Allows(sdk.PermStorage) {
			return nil, denied(fn, sdk.PermStorage)
		}
		var in sdk.KVListRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		keys, err := h.kv.list(ctx, id, in.Prefix)
		if err != nil {
			return nil, err
		}
		return json.Marshal(sdk.KVListResult{Keys: keys})
	case sdk.HostSecretGet:
		if !man.Allows(sdk.PermSecrets) {
			return nil, denied(fn, sdk.PermSecrets)
		}
		if h.deps.Secrets == nil {
			return nil, fmt.Errorf("%s: the host has no secret store", fn)
		}
		var in sdk.SecretRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		value, found, err := h.deps.Secrets(id, in.Key)
		if err != nil {
			return nil, err
		}
		return json.Marshal(sdk.SecretResult{Value: value, Found: found})
	case sdk.HostFSRead:
		var in sdk.FSReadRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		path, err := h.readPath(man, in.Path)
		if err != nil {
			return nil, err
		}
		data, trunc, err := readCapped(path, maxReadFile)
		if err != nil {
			return nil, err
		}
		return json.Marshal(sdk.FSReadResult{Data: data, Truncated: trunc})
	case sdk.HostFSWrite:
		var in sdk.FSWriteRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		if len(in.Data) > maxWriteFile {
			return nil, fmt.Errorf("%s: write of %d bytes exceeds %d", fn, len(in.Data), maxWriteFile)
		}
		path, err := h.writePath(man, in.Path)
		if err != nil {
			return nil, err
		}
		if !in.Create {
			if _, err := os.Stat(path); err != nil {
				return nil, fmt.Errorf("%s: %w", fn, err)
			}
		}
		if err := os.WriteFile(path, in.Data, 0o644); err != nil {
			return nil, err
		}
		return []byte("{}"), nil
	case sdk.HostHTTPFetch:
		var in sdk.HTTPRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		res, err := h.fetch(ctx, man, in)
		if err != nil {
			return nil, err
		}
		return json.Marshal(res)
	case sdk.HostSessionsList:
		if !man.Allows(sdk.PermSessionsRead) {
			return nil, denied(fn, sdk.PermSessionsRead)
		}
		if h.deps.Sessions == nil {
			return nil, fmt.Errorf("%s: the host has no session service", fn)
		}
		var in sdk.SessionsListRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		list, err := h.deps.Sessions.List(in.Limit)
		if err != nil {
			return nil, err
		}
		return json.Marshal(sdk.SessionsListResult{Sessions: list})
	case sdk.HostSessionsGet:
		if !man.Allows(sdk.PermSessionsRead) {
			return nil, denied(fn, sdk.PermSessionsRead)
		}
		if h.deps.Sessions == nil {
			return nil, fmt.Errorf("%s: the host has no session service", fn)
		}
		var in sdk.SessionGetRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		res, err := h.deps.Sessions.Get(in.ID)
		if err != nil {
			return nil, err
		}
		return json.Marshal(res)
	case sdk.HostSessionsSend:
		if !man.Allows(sdk.PermSessionsWrite) {
			return nil, denied(fn, sdk.PermSessionsWrite)
		}
		if h.deps.Sessions == nil {
			return nil, fmt.Errorf("%s: the host has no session service", fn)
		}
		var in sdk.SessionSendRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		sessionID, err := h.deps.Sessions.Send(in)
		if err != nil {
			return nil, err
		}
		return json.Marshal(sdk.SessionSendResult{ID: sessionID})
	case sdk.HostNotify:
		if !man.Allows(sdk.PermNotify) {
			return nil, denied(fn, sdk.PermNotify)
		}
		if h.deps.Notify == nil {
			return nil, fmt.Errorf("%s: notifications are unavailable", fn)
		}
		var in sdk.NotifyRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		h.deps.Notify(in.Title, in.Body)
		return []byte("{}"), nil
	case sdk.HostPanelInvalidate:
		if !man.Allows(sdk.PermUIPanel) {
			return nil, denied(fn, sdk.PermUIPanel)
		}
		var in sdk.PanelInvalidateRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		if h.deps.PanelInvalidated != nil {
			h.deps.PanelInvalidated(id, in.Panel)
		}
		return []byte("{}"), nil
	case sdk.HostEmit:
		var in sdk.EmitRequest
		if err := json.Unmarshal(req, &in); err != nil {
			return nil, err
		}
		if h.deps.Emit != nil {
			h.deps.Emit(id, in.Name, in.Payload)
		}
		return []byte("{}"), nil
	}
	return nil, fmt.Errorf("unknown host function %q", fn)
}

// log writes one line with the plugin's identity attached.
func (h *Host) log(id string, in sdk.LogRequest) {
	message := in.Message
	if len(message) > maxLogLine {
		message = message[:maxLogLine] + "…"
	}
	attrs := []any{"plugin", id, "message", message}
	switch strings.ToLower(in.Level) {
	case "debug":
		h.opts.Logger.Debug("plugin log", attrs...)
	case "warn":
		h.opts.Logger.Warn("plugin log", attrs...)
	case "error":
		h.opts.Logger.Error("plugin log", attrs...)
	default:
		h.opts.Logger.Info("plugin log", attrs...)
	}
}

// denied builds the message a plugin sees for a missing permission.
func denied(fn, perm string) error {
	return fmt.Errorf("%s: permission %s is not granted", fn, perm)
}

// readPath resolves a path for reading and checks the plugin may see it.
func (h *Host) readPath(man *manifest.Plugin, name string) (string, error) {
	path := h.absPath(man, name)
	if inside(man.Dir, path) && man.Allows(sdk.PermFSReadPlugin) {
		return path, nil
	}
	if ws := h.workspace(); ws != "" && inside(ws, path) && man.Allows(sdk.PermFSReadWorkspace) {
		return path, nil
	}
	return "", fmt.Errorf("fs_read: %q is outside the paths this plugin may read", name)
}

// writePath resolves a path for writing; only the workspace is writable, and
// only with fs:write:workspace.
func (h *Host) writePath(man *manifest.Plugin, name string) (string, error) {
	path := h.absPath(man, name)
	ws := h.workspace()
	if ws == "" || !inside(ws, path) || !man.Allows(sdk.PermFSWriteWorkspace) {
		return "", fmt.Errorf("fs_write: %q is outside the paths this plugin may write", name)
	}
	return path, nil
}

// absPath resolves a relative path against the workspace, or the plugin
// directory when no workspace is open.
func (h *Host) absPath(man *manifest.Plugin, name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	base := h.workspace()
	if base == "" {
		base = man.Dir
	}
	return filepath.Join(base, name)
}

// inside reports whether path is inside root, following symlinks so a link
// cannot walk out of the allowed tree.
func inside(root, path string) bool {
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		rootReal = filepath.Clean(root)
	}
	target := filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(target); err == nil {
		target = real
	} else if parent, err := filepath.EvalSymlinks(filepath.Dir(target)); err == nil {
		// A file that does not exist yet: judge its directory.
		target = filepath.Join(parent, filepath.Base(target))
	}
	rel, err := filepath.Rel(rootReal, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// readCapped reads at most max bytes and reports a cut.
func readCapped(path string, max int64) ([]byte, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > max {
		return data[:max], true, nil
	}
	return data, false, nil
}

// fetch performs an outbound request for a host the manifest allows. Redirects
// are checked hop by hop, so a permitted host cannot bounce the plugin to an
// unlisted one.
func (h *Host) fetch(ctx context.Context, man *manifest.Plugin, in sdk.HTTPRequest) (*sdk.HTTPResponse, error) {
	parsed, err := url.Parse(in.URL)
	if err != nil {
		return nil, fmt.Errorf("http_fetch: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("http_fetch: scheme %q is not http(s)", parsed.Scheme)
	}
	if !man.AllowsHost(parsed.Hostname()) {
		return nil, fmt.Errorf("http_fetch: host %q is not in this plugin's permissions", parsed.Hostname())
	}
	method := in.Method
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, in.URL, strings.NewReader(string(in.Body)))
	if err != nil {
		return nil, err
	}
	for k, v := range in.Headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{
		Timeout: httpTimeout,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("http_fetch: too many redirects")
			}
			if !man.AllowsHost(next.URL.Hostname()) {
				return fmt.Errorf("http_fetch: redirect to %q is not permitted", next.URL.Hostname())
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBody+1))
	if err != nil {
		return nil, err
	}
	out := &sdk.HTTPResponse{Status: resp.StatusCode, Headers: map[string]string{}, Body: body}
	if len(body) > maxHTTPBody {
		out.Body = body[:maxHTTPBody]
		out.Truncated = true
	}
	for k := range resp.Header {
		out.Headers[k] = resp.Header.Get(k)
	}
	return out, nil
}
