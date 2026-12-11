package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/tool"
)

const (
	maxFetchBytes    = 256 << 10
	fetchTimeout     = 30 * time.Second
	fetchCacheTTL    = 5 * time.Minute
	maxFetchRedirect = 5
	searchMaxResults = 10
)

// ---------------------------------------------------------------- Fetch

func fetchSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/web/fetch", Title: "Fetch URL", Untrusted: true,
		Description: "Fetch an HTTP(S) URL and return its content as readable text. HTML is converted to text; only text, JSON, XML and CSV responses are returned. Private, loopback and link-local hosts are refused.",
		MaxEffects:  tool.EffectNetwork,
		Schema: json.RawMessage(`{
			"type":"object",
			"required":["url"],
			"properties":{
				"url":{"type":"string","description":"Absolute http or https URL"},
				"maxBytes":{"type":"integer","minimum":1,"maximum":262144,"description":"Maximum response bytes to return"},
				"no_cache":{"type":"boolean","description":"Bypass the in-memory response cache"}
			}
		}`),
		MaxOutput: maxFetchBytes,
		Timeout:   fetchTimeout,
	}
}

// fetchTool retrieves one URL. It is the only builtin that reaches the
// network, so its plan declares the host as both target and access key and
// never asks for write tracking.
type fetchTool struct {
	allowPrivate bool
	cache        *sync.Map
}

func (t fetchTool) Spec() tool.Spec { return fetchSpec() }

func (t fetchTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	raw := strings.TrimSpace(aliasString(m, "url"))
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

type fetchCacheEntry struct {
	body        string
	contentType string
	status      int
	at          time.Time
}

func (t fetchTool) Run(ctx context.Context, _ tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	u, err := parseFetchURL(strings.TrimSpace(aliasString(m, "url")))
	if err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	if err := guardEgress(u, t.allowPrivate); err != nil {
		return tool.ErrorResult(err.Error()), nil
	}
	limit := int64(intArg(m, "maxBytes", maxFetchBytes))
	if limit <= 0 || limit > maxFetchBytes {
		limit = maxFetchBytes
	}
	if t.cache != nil && !boolArg(m, "no_cache", false) {
		if cached, ok := t.cache.Load(u.String()); ok {
			entry := cached.(fetchCacheEntry)
			if time.Since(entry.at) < fetchCacheTTL {
				return fetchResult(entry.status, entry.contentType, truncateBytes(entry.body, int(limit)), u.String()), nil
			}
			t.cache.Delete(u.String())
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot build the request: %v", err)), nil
	}
	req.Header.Set("User-Agent", "Veylo/1.0 (+https://veylo.local)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,text/plain;q=0.8,*/*;q=0.5")
	client := &http.Client{
		Timeout: fetchTimeout,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= maxFetchRedirect {
				return fmt.Errorf("stopped after %d redirects", maxFetchRedirect)
			}
			if err := guardEgress(next.URL, t.allowPrivate); err != nil {
				return err
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot fetch %s: %v", u, err)), nil
	}
	defer resp.Body.Close()

	contentType := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if !isTextContentType(contentType) {
		return tool.ErrorResult(fmt.Sprintf("Unsupported content type %q; only text responses are returned.", contentType)), nil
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
	if isHTML(contentType) {
		text = htmlToText(text)
	}
	if truncated {
		text += fmt.Sprintf("\n\n[response truncated at %d bytes]", limit)
	}
	if t.cache != nil {
		t.cache.Store(u.String(), fetchCacheEntry{body: text, contentType: contentType, status: resp.StatusCode, at: time.Now()})
	}
	return fetchResult(resp.StatusCode, contentType, text, u.String()), nil
}

func fetchResult(status int, contentType, text, requestURL string) tool.Result {
	if status < 200 || status >= 300 {
		return tool.ErrorResult(fmt.Sprintf("HTTP %d %s for %s\n\n%s", status, http.StatusText(status), requestURL, text))
	}
	if strings.TrimSpace(text) == "" {
		return tool.TextResult("(the response body is empty)")
	}
	return tool.TextResult(text)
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
	if u.User != nil {
		return nil, fmt.Errorf("url credentials are not sent; authenticate another way")
	}
	return u, nil
}

// guardEgress refuses loopback, private, link-local and metadata addresses.
// A tool that can fetch arbitrary URLs must not become an SSRF primitive for a
// prompt-injected page.
func guardEgress(u *url.URL, allowPrivate bool) error {
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("url has no host")
	}
	if !allowPrivate && (strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost")) {
		return fmt.Errorf("refusing to fetch a loopback host")
	}
	addrs, err := net.LookupHost(host)
	if err != nil {
		return fmt.Errorf("cannot resolve %s: %w", host, err)
	}
	for _, addr := range addrs {
		ip := net.ParseIP(addr)
		if ip == nil || (!allowPrivate && blockedIP(ip)) {
			return fmt.Errorf("refusing to fetch %s: it resolves to a private or reserved address", host)
		}
	}
	return nil
}

func blockedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() ||
		ip.IsInterfaceLocalMulticast()
}

// isTextContentType reports whether a response can be shown to the model. An
// empty type is treated as text: some servers omit it.
func isTextContentType(ct string) bool {
	if ct == "" || strings.HasPrefix(ct, "text/") {
		return true
	}
	switch ct {
	case "application/json", "application/xml", "application/xhtml+xml",
		"application/ld+json", "application/javascript", "application/x-ndjson",
		"application/x-yaml", "application/yaml":
		return true
	}
	return strings.HasSuffix(ct, "+json") || strings.HasSuffix(ct, "+xml")
}

func isHTML(ct string) bool {
	return ct == "text/html" || ct == "application/xhtml+xml"
}

// compileHTMLPatterns returns the small regex set htmlToText needs. Compiling
// per call keeps the package free of mutable globals; a fetch is IO-bound
// enough that the compile is invisible.
func compileHTMLPatterns() (script, style, comment *regexp.Regexp, noise []*regexp.Regexp, br, li, heading, link, tag, space, blank *regexp.Regexp) {
	return regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`),
		regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`),
		regexp.MustCompile(`(?s)<!--.*?-->`),
		[]*regexp.Regexp{
			regexp.MustCompile(`(?is)<nav[^>]*>.*?</nav>`),
			regexp.MustCompile(`(?is)<header[^>]*>.*?</header>`),
			regexp.MustCompile(`(?is)<footer[^>]*>.*?</footer>`),
			regexp.MustCompile(`(?is)<aside[^>]*>.*?</aside>`),
			regexp.MustCompile(`(?is)<noscript[^>]*>.*?</noscript>`),
			regexp.MustCompile(`(?is)<svg[^>]*>.*?</svg>`),
			regexp.MustCompile(`(?is)<form[^>]*>.*?</form>`),
		},
		regexp.MustCompile(`(?i)<(br|/p|/div|/li|/tr|/h[1-6]|/pre|/blockquote)\s*/?>`),
		regexp.MustCompile(`(?i)<li[^>]*>`),
		regexp.MustCompile(`(?is)<h([1-6])[^>]*>(.*?)</h[1-6]>`),
		regexp.MustCompile(`(?is)<a[^>]*href="([^"]*)"[^>]*>(.*?)</a>`),
		regexp.MustCompile(`(?s)<[^>]+>`),
		regexp.MustCompile(`[ 	]+`),
		regexp.MustCompile(`
{3,}`)
}

// htmlToText converts a page to readable text with headings, list markers and
// link targets. It is deliberately conservative: script and style bodies never
// reach the model, and links keep their URL when the label differs.
func htmlToText(page string) string {
	script, style, comment, noise, br, li, heading, link, tag, space, blank := compileHTMLPatterns()
	page = comment.ReplaceAllString(page, "")
	page = script.ReplaceAllString(page, "")
	page = style.ReplaceAllString(page, "")
	for _, pattern := range noise {
		page = pattern.ReplaceAllString(page, "")
	}
	page = heading.ReplaceAllStringFunc(page, func(m string) string {
		sub := heading.FindStringSubmatch(m)
		if len(sub) < 3 {
			return m
		}
		level, _ := strconv.Atoi(sub[1])
		title := strings.TrimSpace(tag.ReplaceAllString(sub[2], ""))
		return "\n" + strings.Repeat("#", level) + " " + title + "\n"
	})
	page = link.ReplaceAllStringFunc(page, func(m string) string {
		sub := link.FindStringSubmatch(m)
		if len(sub) < 3 {
			return m
		}
		label := strings.TrimSpace(tag.ReplaceAllString(sub[2], ""))
		href := strings.TrimSpace(sub[1])
		if label == "" {
			return href
		}
		if href == "" || strings.Contains(label, href) {
			return label
		}
		return label + " (" + href + ")"
	})
	page = li.ReplaceAllString(page, "\n- ")
	page = br.ReplaceAllString(page, "\n")
	page = tag.ReplaceAllString(page, "")
	page = html.UnescapeString(page)
	page = space.ReplaceAllString(page, " ")
	lines := strings.Split(page, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	page = strings.Join(lines, "\n")
	page = blank.ReplaceAllString(page, "\n\n")
	return strings.TrimSpace(page)
}

// ---------------------------------------------------------------- Web search

func webSearchSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/web/search", Title: "Web search", Untrusted: true,
		Description: "Search the web. Returns result blocks with titles and URLs.\n\n" +
			"- `allowed_domains` / `blocked_domains` filter results.\n" +
			"- After answering from results, end with a \"Sources:\" list of the URLs you used as markdown links.",
		MaxEffects: tool.EffectNetwork,
		Schema: json.RawMessage(`{
			"type":"object","required":["query"],
			"properties":{
				"query":{"type":"string","description":"The search query"},
				"allowed_domains":{"type":"array","items":{"type":"string"},"description":"Only return results from these domains"},
				"blocked_domains":{"type":"array","items":{"type":"string"},"description":"Never return results from these domains"},
				"max_results":{"type":"integer","minimum":1,"maximum":20,"description":"Maximum number of results. Defaults to 10."}
			}
		}`),
		MaxOutput: 32 << 10,
		Timeout:   60 * time.Second,
	}
}

type webSearchTool struct{ allowPrivate bool }

func (t webSearchTool) Spec() tool.Spec { return webSearchSpec() }

func (t webSearchTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	if strings.TrimSpace(aliasString(m, "query")) == "" {
		return tool.Plan{}, fmt.Errorf("query is required")
	}
	return tool.Plan{
		Effects: tool.EffectNetwork,
		Targets: []tool.Target{{Kind: tool.TargetHost, Value: "html.duckduckgo.com"}},
		Access:  []tool.Access{{Key: "net:html.duckduckgo.com", Mode: tool.AccessRead}},
	}, nil
}

type searchResult struct {
	title   string
	url     string
	snippet string
}

func (t webSearchTool) Run(ctx context.Context, _ tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	query := strings.TrimSpace(aliasString(m, "query"))
	if query == "" {
		return tool.ErrorResult("query is required"), nil
	}
	results, err := duckDuckGoSearch(ctx, query, t.allowPrivate)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("The search failed: %v", err)), nil
	}
	allowed := stringList(m, "allowed_domains")
	blocked := stringList(m, "blocked_domains")
	limit := intArg(m, "max_results", searchMaxResults)
	if limit <= 0 || limit > 20 {
		limit = searchMaxResults
	}
	filtered := results[:0]
	for _, result := range results {
		host := domainOf(result.url)
		if !domainAllowed(host, allowed, blocked) {
			continue
		}
		filtered = append(filtered, result)
	}
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	if len(filtered) == 0 {
		return tool.TextResult("No results found."), nil
	}
	var b strings.Builder
	for i, result := range filtered {
		fmt.Fprintf(&b, "%d. %s\n   %s\n", i+1, result.title, result.url)
		if result.snippet != "" {
			fmt.Fprintf(&b, "   %s\n", result.snippet)
		}
	}
	return tool.TextResult(b.String()), nil
}

// duckDuckGoSearch queries the HTML endpoint. It is a dependency-free default
// so the tool works without a search API key; a provider-native search can be
// wired later through the same result shape.
func duckDuckGoSearch(ctx context.Context, query string, allowPrivate bool) ([]searchResult, error) {
	form := url.Values{"q": {query}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://html.duckduckgo.com/html/", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Veylo/1.0 (+https://veylo.local)")
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= maxFetchRedirect {
			return fmt.Errorf("stopped after %d redirects", maxFetchRedirect)
		}
		return guardEgress(next.URL, allowPrivate)
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	page := string(body)
	resultPattern := regexp.MustCompile(`(?is)<a[^>]*class="result__a"[^>]*>.*?</a>`)
	hrefPattern := regexp.MustCompile(`(?i)href="([^"]+)"`)
	titlePattern := regexp.MustCompile(`(?is)<a[^>]*>(.*?)</a>`)
	snippetPattern := regexp.MustCompile(`(?is)<a[^>]+class="result__snippet"[^>]*>(.*?)</a>`)
	linkMatches := resultPattern.FindAllString(page, -1)
	snippetMatches := snippetPattern.FindAllStringSubmatch(page, -1)
	out := make([]searchResult, 0, len(linkMatches))
	for i, anchor := range linkMatches {
		href := ""
		if sub := hrefPattern.FindStringSubmatch(anchor); len(sub) > 1 {
			href = html.UnescapeString(sub[1])
		}
		if strings.Contains(href, "uddg=") {
			if parsed, err := url.Parse(href); err == nil {
				if target := parsed.Query().Get("uddg"); target != "" {
					href = target
				}
			}
		}
		title := ""
		if sub := titlePattern.FindStringSubmatch(anchor); len(sub) > 1 {
			title = strings.TrimSpace(regexp.MustCompile(`(?s)<[^>]+>`).ReplaceAllString(sub[1], ""))
		}
		result := searchResult{title: html.UnescapeString(title), url: href}
		if i < len(snippetMatches) {
			snippet := strings.TrimSpace(regexp.MustCompile(`(?s)<[^>]+>`).ReplaceAllString(snippetMatches[i][1], ""))
			result.snippet = html.UnescapeString(snippet)
		}
		out = append(out, result)
	}
	return out, nil
}

func domainOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func domainAllowed(host string, allowed, blocked []string) bool {
	for _, b := range blocked {
		b = strings.ToLower(strings.TrimSpace(b))
		if b != "" && (host == b || strings.HasSuffix(host, "."+b)) {
			return false
		}
	}
	if len(allowed) == 0 {
		return true
	}
	for _, a := range allowed {
		a = strings.ToLower(strings.TrimSpace(a))
		if a != "" && (host == a || strings.HasSuffix(host, "."+a)) {
			return true
		}
	}
	return false
}
