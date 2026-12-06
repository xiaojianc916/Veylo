package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"poietica/internal/agent/tool"
)

// maxFetchBytes is the hard cap on one response body. Larger pages are
// truncated; the tool tells the model so rather than streaming forever.
const maxFetchBytes = 256 << 10

func fetchSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/web/fetch", Title: "Fetch URL",
		Description: "Fetch an HTTP(S) URL and return the response body as text. Only text, JSON, XML and CSV responses are returned.",
		MaxEffects:  tool.EffectNetwork,
		Schema:      fetchSchema(), MaxOutput: maxFetchBytes,
		Timeout: 30 * time.Second,
	}
}

func fetchSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"required":["url"],
		"properties":{
			"url":{"type":"string","description":"Absolute http or https URL"},
			"maxBytes":{"type":"integer","minimum":1,"maximum":262144}
		}
	}`)
}

// fetchTool retrieves one URL. It is the only builtin that reaches the
// network, so its plan declares the host as both target and access key and
// never asks for write tracking.
type fetchTool struct{}

func (fetchTool) Spec() tool.Spec { return fetchSpec() }

func (fetchTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	raw := strings.TrimSpace(stringArg(m, "url"))
	u, err := parseFetchURL(raw)
	if err != nil {
		return tool.Plan{}, err
	}
	return tool.Plan{
		Effects: tool.EffectNetwork,
		Targets: []tool.Target{{Kind: tool.TargetHost, Value: u.Hostname()}},
		Access:  []tool.Access{{Key: "net:" + u.Hostname(), Mode: tool.AccessRead}},
	}, nil
}

func (fetchTool) Run(ctx context.Context, _ tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	u, err := parseFetchURL(strings.TrimSpace(stringArg(m, "url")))
	if err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot build the request: %v", err)), nil
	}
	req.Header.Set("User-Agent", "Poietica/1.0")
	req.Header.Set("Accept", "text/*, application/json, application/xml, application/xhtml+xml, text/csv;q=0.8")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot fetch %s: %v", u, err)), nil
	}
	defer resp.Body.Close()

	contentType := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if !isTextContentType(contentType) {
		return tool.ErrorResult(fmt.Sprintf("Unsupported content type %q; only text responses are returned.", contentType)), nil
	}

	limit := int64(intArg(m, "maxBytes", maxFetchBytes))
	if limit <= 0 || limit > maxFetchBytes {
		limit = maxFetchBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot read the response: %v", err)), nil
	}
	truncated := int64(len(body)) > limit
	if truncated {
		body = body[:limit]
	}
	text := string(body)
	if truncated {
		text += fmt.Sprintf("\n\n[response truncated at %d bytes]", limit)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return tool.ErrorResult(fmt.Sprintf("HTTP %d %s\n\n%s", resp.StatusCode, http.StatusText(resp.StatusCode), text)), nil
	}
	return tool.TextResult(text), nil
}

// parseFetchURL accepts only absolute http(s) URLs, which keeps the tool from
// reading local files through file:// or other schemes.
func parseFetchURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, fmt.Errorf("url is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported scheme %q; use http or https", u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("url has no host")
	}
	return u, nil
}

// isTextContentType reports whether a response can be shown to the model. An
// empty type is treated as text: some servers omit it.
func isTextContentType(ct string) bool {
	if ct == "" || strings.HasPrefix(ct, "text/") {
		return true
	}
	switch ct {
	case "application/json", "application/xml", "application/xhtml+xml",
		"application/ld+json", "application/javascript", "application/x-ndjson":
		return true
	}
	return strings.HasSuffix(ct, "+json") || strings.HasSuffix(ct, "+xml")
}
