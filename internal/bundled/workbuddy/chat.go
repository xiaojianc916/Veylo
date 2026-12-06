package workbuddy

// Chat request preparation and response repair. WorkBuddy's chat endpoint is
// OpenAI-compatible but refuses several shapes an agent client sends: a
// non-WorkBuddy client's opening lines, tool schemas Kimi's validator rejects,
// object-form tool_choice, and a first message that isn't system. It also
// gives every reply the desktop client's ids so usage stays grouped.

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	maxBodyBytes  = 64 << 20
	maxErrorBytes = 64 << 10
	smallBudget   = 1024
	defaultSystem = "You are a helpful assistant."
)

// flaggedRules returns the opening-line rewrites. They are built per call
// instead of living in a package variable; regexp compilation is cheap next
// to a network request.
func flaggedRules() []struct {
	re *regexp.Regexp
	to string
} {
	return []struct {
		re *regexp.Regexp
		to string
	}{
		{regexp.MustCompile(`(?i)You are Claude Code, Anthropic['’]s official CLI for Claude`), "You are Claude Code, Anthropic's CLI for Claude"},
		{regexp.MustCompile(`(?i)Main branch \(you will usually use this for PRs\)`), "Main branch (usually the base for PRs)"},
		{regexp.MustCompile(`(?i)Codex CLI is an open source project led by OpenAI\.`), "The Codex CLI is an open source project led by OpenAI."},
		{regexp.MustCompile(`(?i)You are an AI agent, powered by DeepSeek Harness\.?`), "You are an AI agent, powered by DeepSeek Harness."},
		{regexp.MustCompile(`(?i)Web GUI whose URL the runtime context names\.\s+When the user refers`), "Web GUI whose URL the runtime context names. The interface, when the user refers"},
	}
}

// Patterns are functions so no package-level mutable state exists. Callers
// compile what they use; each chat response already waits on the network.
func openerPattern() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(\bYou are (?:an?|the)\s[^\n.,]{0,60}?\b(?:agent|assistant))\s+(powered by|running on|running in|built on|based on)\b`)
}

func badSignaturePattern() *regexp.Regexp {
	return regexp.MustCompile(`(?i)thinking_signature_invalid|invalid\s+` + "`?" + `signature` + "`?" + `\s+in\s+` + "`?" + `thinking|block is bound to a different conversation|"internal_code"\s*:\s*"?11159`)
}

func refusedWordsPattern() *regexp.Regexp {
	return regexp.MustCompile(`(?i)unapproved channel|illegal api invocation`)
}

func afterToolsPattern() *regexp.Regexp {
	return regexp.MustCompile(`(?i)must end with a user message|["']code["']\s*:\s*["']?11153`)
}

func unflagged(s string) string {
	for _, rule := range flaggedRules() {
		s = rule.re.ReplaceAllString(s, rule.to)
	}
	return s
}

func unflagMessages(msgs []any) ([]any, bool) {
	changed := false
	for i := len(msgs) - 1; i >= 0; i-- {
		m, _ := msgs[i].(map[string]any)
		if m == nil {
			continue
		}
		drop := false
		switch content := m["content"].(type) {
		case string:
			next := unflagged(content)
			if next == content {
				continue
			}
			changed = true
			if strings.TrimSpace(next) != "" || m["role"] != "system" {
				m["content"] = next
			} else {
				drop = true
			}
		case []any:
			var kept []any
			here := false
			for _, raw := range content {
				part, _ := raw.(map[string]any)
				text, ok := part["text"].(string)
				if part == nil || !ok {
					kept = append(kept, raw)
					continue
				}
				next := unflagged(text)
				if next == text {
					kept = append(kept, raw)
					continue
				}
				here = true
				if strings.TrimSpace(next) != "" {
					part["text"] = next
					kept = append(kept, part)
				}
			}
			if !here {
				continue
			}
			changed = true
			if len(kept) > 0 || m["role"] != "system" {
				m["content"] = kept
			} else {
				drop = true
			}
		}
		if drop {
			msgs = append(msgs[:i], msgs[i+1:]...)
		}
	}
	return msgs, changed
}

func textOf(content any) string {
	if s, ok := content.(string); ok {
		return s
	}
	list, _ := content.([]any)
	var parts []string
	for _, raw := range list {
		if p, ok := raw.(map[string]any); ok {
			if s, ok := p["text"].(string); ok && s != "" {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func commaPaused(msg map[string]any) bool {
	role, _ := msg["role"].(string)
	if role != "system" && role != "assistant" {
		return false
	}
	changed := false
	switch content := msg["content"].(type) {
	case string:
		next := openerPattern().ReplaceAllString(content, "$1, $2")
		if next != content {
			msg["content"] = next
			changed = true
		}
	case []any:
		for _, raw := range content {
			p, _ := raw.(map[string]any)
			if p == nil {
				continue
			}
			s, ok := p["text"].(string)
			if !ok {
				continue
			}
			next := openerPattern().ReplaceAllString(s, "$1, $2")
			if next != s {
				p["text"] = next
				changed = true
			}
		}
	}
	return changed
}

func reasoningText(m map[string]any) string {
	if s, ok := m["reasoning_content"].(string); ok && s != "" {
		return s
	}
	if details, ok := m["reasoning_details"].([]any); ok {
		var b strings.Builder
		for _, raw := range details {
			d, _ := raw.(map[string]any)
			if d == nil {
				continue
			}
			if s, ok := d["text"].(string); ok {
				b.WriteString(s)
			} else if s, ok := d["summary"].(string); ok {
				b.WriteString(s)
			}
		}
		return b.String()
	}
	return ""
}

func asReasoning(msgs []any) bool {
	changed := false
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m == nil || m["role"] != "assistant" {
			continue
		}
		_, hasContent := m["reasoning_content"]
		_, hasDetails := m["reasoning_details"]
		if !hasContent && !hasDetails {
			continue
		}
		text := reasoningText(m)
		if text != "" {
			if cur, ok := m["reasoning"].(string); !ok || cur == "" {
				m["reasoning"] = text
			}
		}
		delete(m, "reasoning_content")
		delete(m, "reasoning_details")
		changed = true
	}
	return changed
}

func emptyContent(v any) bool {
	switch c := v.(type) {
	case nil:
		return true
	case string:
		return c == ""
	case []any:
		for _, raw := range c {
			p, _ := raw.(map[string]any)
			if p == nil || p["type"] != "text" || textOf(p["text"]) != "" {
				return false
			}
		}
		return true
	}
	return false
}

func callTextFor(model string, msgs []any) bool {
	if !regexp.MustCompile(`(?i)^kimi-k3\.1-pro(?:-|$)`).MatchString(model) {
		return false
	}
	changed := false
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m == nil || m["role"] != "assistant" {
			continue
		}
		calls, ok := m["tool_calls"].([]any)
		if !ok || len(calls) == 0 || !emptyContent(m["content"]) {
			continue
		}
		m["content"] = " "
		changed = true
	}
	return changed
}

func hasBlock(m map[string]any, typ string) bool {
	content, ok := m["content"].([]any)
	if !ok {
		return false
	}
	for _, raw := range content {
		if p, ok := raw.(map[string]any); ok && p["type"] == typ {
			return true
		}
	}
	return false
}

func answeredBefore(msgs []any, i int) bool {
	if m, _ := msgs[i].(map[string]any); m != nil && hasBlock(m, "tool_result") {
		return true
	}
	j := i - 1
	for j >= 0 {
		m, _ := msgs[j].(map[string]any)
		if m == nil || m["role"] != "system" {
			break
		}
		j--
	}
	if j < 0 {
		return false
	}
	prev, _ := msgs[j].(map[string]any)
	if prev == nil {
		return false
	}
	if prev["role"] == "tool" {
		return true
	}
	if prev["role"] == "user" && hasBlock(prev, "tool_result") {
		return true
	}
	if prev["role"] != "assistant" {
		return false
	}
	if calls, ok := prev["tool_calls"].([]any); ok && len(calls) > 0 {
		return true
	}
	return hasBlock(prev, "tool_use")
}

// signatureParts is a message's text and a digest of every non-text part.
func signatureParts(content any) []string {
	switch c := content.(type) {
	case string:
		if c != "" {
			return []string{c}
		}
	case []any:
		var out []string
		for _, raw := range c {
			p, _ := raw.(map[string]any)
			if p == nil {
				continue
			}
			typ, _ := p["type"].(string)
			if typ == "" || typ == "text" {
				if s, ok := p["text"].(string); ok && s != "" {
					out = append(out, s)
				}
				continue
			}
			if typ == "tool_result" || typ == "tool-result" {
				continue
			}
			data, _ := json.Marshal(p)
			sum := sha256.Sum256(data)
			out = append(out, "["+typ+":"+hex.EncodeToString(sum[:])[:8]+"]")
		}
		return out
	}
	return nil
}

func conversationParts(chat map[string]any, session string) []string {
	if session != "" {
		return []string{"session:" + session}
	}
	msgs, _ := chat["messages"].([]any)
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m == nil || m["role"] != "user" {
			continue
		}
		if sig := signatureParts(m["content"]); len(sig) > 0 {
			return append([]string{"first:"}, sig...)
		}
	}
	return nil
}

func turnParts(chat map[string]any) []string {
	msgs, _ := chat["messages"].([]any)
	for i := len(msgs) - 1; i >= 0; i-- {
		m, _ := msgs[i].(map[string]any)
		if m == nil || m["role"] != "user" || answeredBefore(msgs, i) {
			continue
		}
		if sig := signatureParts(m["content"]); len(sig) > 0 {
			return append([]string{fmt.Sprintf("u%d:", i)}, sig...)
		}
		return nil
	}
	return nil
}

// attend sets WorkBuddy's own conversation, turn and message ids.
func attend(h http.Header, chat map[string]any, session, scope, salt string) []string {
	conv := conversationParts(chat, session)
	turn := turnParts(chat)
	msg := randomHex(16)
	h.Set("X-Conversation-Message-ID", msg)
	h.Set("X-Request-ID", msg)
	var set []string
	own := func(kind string, pieces []string) string {
		if scope != "" {
			pieces = append([]string{"account:" + scope, "|"}, pieces...)
		}
		return hashID(salt, kind, pieces)
	}
	if h.Get("X-Conversation-Request-ID") == "" {
		if len(turn) > 0 {
			h.Set("X-Conversation-Request-ID", own("turn", turn))
		} else {
			h.Set("X-Conversation-Request-ID", randomHex(16))
		}
		set = append(set, "X-Conversation-Request-ID")
	}
	if len(conv) > 0 && h.Get("X-Conversation-ID") == "" {
		h.Set("X-Conversation-ID", own("conversation", conv))
		set = append(set, "X-Conversation-ID")
	}
	return set
}

func scopeOf(creds Credentials) string {
	return creds.UID + "|" + creds.EnterpriseID + "|" + func() string {
		if creds.Type == AuthAPI {
			return creds.Key
		}
		return ""
	}()
}

// ---- tool schemas ---------------------------------------------------------------

// validJSONType reports whether a tool-schema type name is one the
// WorkBuddy validator accepts.
func validJSONType(name string) bool {
	switch name {
	case "string", "number", "integer", "boolean", "object", "array", "null":
		return true
	}
	return false
}

// The schema walkers use these names; returning fresh slices keeps package
// state out of the picture.
func subSchemaSingle() []string {
	return []string{"items", "additionalItems", "unevaluatedItems", "contains", "not", "if", "then", "else", "propertyNames", "additionalProperties", "unevaluatedProperties"}
}

func subSchemaList() []string {
	return []string{"anyOf", "oneOf", "allOf", "prefixItems"}
}

func subSchemaMap() []string {
	return []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas"}
}

// validToolName reports whether a model-facing tool name matches the
// characters WorkBuddy accepts.
func validToolName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func fitSchema(s map[string]any, depth int) bool {
	if s == nil || depth > 64 {
		return false
	}
	changed := false
	if p, ok := s["pattern"].(string); ok && strings.Contains(p, `\0`) {
		next := strings.ReplaceAll(p, `\0`, `\u0000`)
		if next != p {
			s["pattern"] = next
			changed = true
		}
	}
	if s["pattern"] == `^[^\uD800-\uDFFF]*$` {
		delete(s, "pattern")
		changed = true
	}
	if list, ok := s["items"].([]any); ok {
		var kept []any
		for _, v := range list {
			if asMap(v) != nil {
				kept = append(kept, v)
			}
		}
		if len(kept) == 0 {
			s["items"] = map[string]any{}
		} else if len(kept) == 1 {
			s["items"] = kept[0]
		} else {
			s["items"] = map[string]any{"anyOf": kept}
		}
		delete(s, "additionalItems")
		changed = true
	}
	for _, v := range s {
		if child := asMap(v); child != nil && fitSchema(child, depth+1) {
			changed = true
		}
	}
	return changed
}

func fitEnumValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	case float64:
		if x == float64(int64(x)) {
			return "integer"
		}
		return "number"
	case bool:
		return "boolean"
	case string:
		return "string"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func fitEnum(s map[string]any) bool {
	raw, ok := s["enum"]
	if !ok {
		return false
	}
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		delete(s, "enum")
		return true
	}
	listed := map[string]bool{}
	switch typ := s["type"].(type) {
	case string:
		listed[typ] = true
	case []any:
		for _, t := range typ {
			if v, ok := t.(string); ok {
				listed[v] = true
			}
		}
	}
	nonNull := 0
	for t := range listed {
		if t != "null" {
			nonNull++
		}
	}
	if nonNull == 1 {
		return false
	}
	byType := map[string][]any{}
	for _, v := range list {
		t := fitEnumValue(v)
		byType[t] = append(byType[t], v)
	}
	if ints, ok := byType["integer"]; ok {
		byType["number"] = append(byType["number"], ints...)
		delete(byType, "integer")
	}
	hasNull := false
	if _, ok := byType["null"]; ok {
		hasNull = true
		delete(byType, "null")
	}
	if len(byType) <= 1 {
		var want any = "null"
		for t := range byType {
			want = t
		}
		if hasNull && want != "null" {
			want = []string{want.(string), "null"}
		}
		if fmt.Sprint(want) == fmt.Sprint(s["type"]) {
			return false
		}
		s["type"] = want
		return true
	}
	var split []any
	for t, values := range byType {
		split = append(split, map[string]any{"type": t, "enum": values})
	}
	if hasNull {
		split = append(split, map[string]any{"type": "null"})
	}
	delete(s, "enum")
	delete(s, "type")
	if anyOf, ok := s["anyOf"].([]any); ok {
		s["allOf"] = append(anyOf, map[string]any{"anyOf": split})
	} else {
		s["anyOf"] = split
	}
	return true
}

func fitShape(s map[string]any, depth int) bool {
	if s == nil || depth > 64 {
		return false
	}
	changed := false
	if raw, ok := s["type"]; ok {
		var uniq []string
		seen := map[string]bool{}
		push := func(t any) {
			str, _ := t.(string)
			str = strings.ToLower(str)
			if validJSONType(str) && !seen[str] {
				seen[str] = true
				uniq = append(uniq, str)
			}
		}
		if list, ok := raw.([]any); ok {
			for _, t := range list {
				push(t)
			}
		} else {
			push(raw)
		}
		var want any
		if len(uniq) == 1 {
			want = uniq[0]
		} else if len(uniq) > 1 {
			want = uniq
		}
		if fmt.Sprint(want) != fmt.Sprint(raw) {
			if want == nil {
				delete(s, "type")
			} else {
				s["type"] = want
			}
			changed = true
		}
	}
	if raw, ok := s["required"]; ok {
		list, ok := raw.([]any)
		if !ok {
			delete(s, "required")
			changed = true
		} else {
			var kept []any
			for _, v := range list {
				if _, ok := v.(string); ok {
					kept = append(kept, v)
				}
			}
			if len(kept) != len(list) {
				s["required"] = kept
				changed = true
			}
		}
	}
	if fitEnum(s) {
		changed = true
	}
	for _, key := range subSchemaSingle() {
		v, ok := s[key]
		if !ok {
			continue
		}
		if b, ok := v.(bool); ok && key != "additionalProperties" && key != "unevaluatedProperties" {
			if b {
				s[key] = map[string]any{}
			} else {
				s[key] = map[string]any{"not": map[string]any{}}
			}
			changed = true
			v = s[key]
		}
		if child := asMap(v); child != nil && fitShape(child, depth+1) {
			changed = true
		}
	}
	for _, key := range subSchemaList() {
		list, ok := s[key].([]any)
		if !ok {
			continue
		}
		for i, v := range list {
			if b, ok := v.(bool); ok {
				if b {
					list[i] = map[string]any{}
				} else {
					list[i] = map[string]any{"not": map[string]any{}}
				}
				changed = true
			}
			if child := asMap(list[i]); child != nil && fitShape(child, depth+1) {
				changed = true
			}
		}
	}
	for _, key := range subSchemaMap() {
		m := asMap(s[key])
		if m == nil {
			continue
		}
		for name, v := range m {
			if b, ok := v.(bool); ok {
				if b {
					m[name] = map[string]any{}
				} else {
					m[name] = map[string]any{"not": map[string]any{}}
				}
				changed = true
			}
			if child := asMap(m[name]); child != nil && fitShape(child, depth+1) {
				changed = true
			}
		}
	}
	return changed
}

func localRef(root map[string]any, v any) map[string]any {
	m := asMap(v)
	if m == nil {
		return nil
	}
	ref, _ := m["$ref"].(string)
	if !strings.HasPrefix(ref, "#/") {
		return m
	}
	var at any = root
	for _, key := range strings.Split(ref[2:], "/") {
		key = strings.ReplaceAll(strings.ReplaceAll(key, "~1", "/"), "~0", "~")
		next := asMap(at)
		if next == nil {
			return nil
		}
		at = next[key]
	}
	return asMap(at)
}

func objectRoot(ps, root map[string]any, depth int) bool {
	unions := false
	for _, key := range []string{"allOf", "anyOf", "oneOf"} {
		if _, ok := ps[key].([]any); ok {
			unions = true
		}
	}
	if ps["type"] == "object" && !unions {
		return false
	}
	props := asMap(ps["properties"])
	if props == nil {
		props = map[string]any{}
	}
	var required []string
	if raw, ok := ps["required"].([]any); ok {
		for _, v := range raw {
			if s, ok := v.(string); ok {
				required = append(required, s)
			}
		}
	}
	if branches, ok := ps["allOf"].([]any); ok {
		for _, b0 := range branches {
			b := localRef(root, b0)
			if b == nil {
				continue
			}
			if depth < 8 {
				copy := deepCopyMap(b)
				objectRoot(copy, root, depth+1)
				b = copy
			}
			for k, v := range asMap(b["properties"]) {
				if _, exists := props[k]; !exists {
					props[k] = v
				}
			}
			if list, ok := b["required"].([]any); ok {
				for _, v := range list {
					if s, ok := v.(string); ok {
						required = append(required, s)
					}
				}
			}
		}
	}
	var objs []map[string]any
	for _, key := range []string{"anyOf", "oneOf"} {
		branches, _ := ps[key].([]any)
		for _, b0 := range branches {
			b := localRef(root, b0)
			if b == nil {
				continue
			}
			if depth < 8 {
				copy := deepCopyMap(b)
				objectRoot(copy, root, depth+1)
				b = copy
			}
			if b["type"] != "object" && b["properties"] == nil {
				continue
			}
			objs = append(objs, b)
		}
	}
	from := map[string][]any{}
	for _, b := range objs {
		for k, v := range asMap(b["properties"]) {
			if _, exists := props[k]; exists {
				continue
			}
			dupe := false
			for _, prev := range from[k] {
				a, _ := json.Marshal(prev)
				c, _ := json.Marshal(v)
				if bytes.Equal(a, c) {
					dupe = true
					break
				}
			}
			if !dupe {
				from[k] = append(from[k], v)
			}
		}
	}
	for k, list := range from {
		if len(list) == 1 {
			props[k] = list[0]
		} else {
			props[k] = map[string]any{"anyOf": list}
		}
	}
	if len(objs) > 0 {
		first := asMap(objs[0]["properties"])
		for k := range first {
			all := true
			for _, b := range objs {
				found := false
				if list, ok := b["required"].([]any); ok {
					for _, v := range list {
						if v == k {
							found = true
							break
						}
					}
				}
				if !found {
					all = false
					break
				}
			}
			if all {
				required = append(required, k)
			}
		}
	}
	for _, key := range []string{"allOf", "anyOf", "oneOf"} {
		delete(ps, key)
	}
	ps["type"] = "object"
	ps["properties"] = props
	seen := map[string]bool{}
	var req []any
	for _, k := range required {
		if _, ok := props[k]; ok && !seen[k] {
			seen[k] = true
			req = append(req, k)
		}
	}
	if len(req) > 0 {
		ps["required"] = req
	} else {
		delete(ps, "required")
	}
	return true
}

func deepCopyMap(m map[string]any) map[string]any {
	raw, _ := json.Marshal(m)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func objectBranch(root map[string]any, v any, seen []string) bool {
	m := asMap(v)
	if m == nil {
		return false
	}
	if typ, ok := m["type"]; ok {
		return typ == "object"
	}
	ref, _ := m["$ref"].(string)
	if ref == "" || len(seen) > 16 {
		return false
	}
	for _, s := range seen {
		if s == ref {
			return false
		}
	}
	t := localRef(root, m)
	return t != nil && objectBranch(root, t, append(seen, ref))
}

func typeUnions(s map[string]any, root map[string]any, depth int) bool {
	if s == nil || depth > 64 {
		return false
	}
	if root == nil {
		root = s
	}
	changed := false
	if _, hasType := s["type"]; !hasType {
		if branches, ok := s["oneOf"].([]any); ok && len(branches) > 0 {
			all := true
			for _, b := range branches {
				if !objectBranch(root, b, nil) {
					all = false
					break
				}
			}
			if all {
				s["type"] = "object"
				changed = true
			}
		}
	}
	for _, key := range subSchemaSingle() {
		if child := asMap(s[key]); child != nil && typeUnions(child, root, depth+1) {
			changed = true
		}
	}
	for _, key := range subSchemaList() {
		if list, ok := s[key].([]any); ok {
			for _, raw := range list {
				if child := asMap(raw); child != nil && typeUnions(child, root, depth+1) {
					changed = true
				}
			}
		}
	}
	for _, key := range subSchemaMap() {
		for _, raw := range asMap(s[key]) {
			if child := asMap(raw); child != nil && typeUnions(child, root, depth+1) {
				changed = true
			}
		}
	}
	return changed
}

func safeToolName(name string, taken map[string]bool) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	base := b.String()
	if base == "" {
		base = "tool"
	}
	n := base
	for i := 2; taken[n]; i++ {
		n = fmt.Sprintf("%s_%d", base, i)
	}
	taken[n] = true
	return n
}

// fitTools mends names and parameter schemas, and rewrites history calls to
// the safe names. names maps safe -> original for the response.
func fitTools(chat map[string]any) (changed bool, names map[string]string) {
	names = map[string]string{}
	tools, ok := chat["tools"].([]any)
	if !ok || len(tools) == 0 {
		return false, names
	}
	taken := map[string]bool{}
	for _, raw := range tools {
		t, _ := raw.(map[string]any)
		fn := asMap(t["function"])
		if fn == nil {
			continue
		}
		if name, ok := fn["name"].(string); ok && validToolName(name) {
			taken[name] = true
		}
	}
	theirs := map[string]string{}
	for _, raw := range tools {
		t, _ := raw.(map[string]any)
		if t == nil {
			continue
		}
		fn := asMap(t["function"])
		if fn == nil {
			continue
		}
		if name, ok := fn["name"].(string); ok && !validToolName(name) {
			safe := safeToolName(name, taken)
			names[safe] = name
			theirs[name] = safe
			fn["name"] = safe
			changed = true
		}
		params, ok := fn["parameters"].(map[string]any)
		if !ok {
			fn["parameters"] = map[string]any{"type": "object", "properties": map[string]any{}}
			changed = true
			continue
		}
		if fitSchema(params, 0) {
			changed = true
		}
		if fitShape(params, 0) {
			changed = true
		}
		if typeUnions(params, nil, 0) {
			changed = true
		}
		if objectRoot(params, params, 0) {
			changed = true
		}
	}
	if len(theirs) > 0 {
		msgs, _ := chat["messages"].([]any)
		for _, raw := range msgs {
			m, _ := raw.(map[string]any)
			if m == nil {
				continue
			}
			if calls, ok := m["tool_calls"].([]any); ok {
				for _, c := range calls {
					call, _ := c.(map[string]any)
					fn := asMap(call["function"])
					if fn == nil {
						continue
					}
					if safe, ok := theirs[fmt.Sprint(fn["name"])]; ok {
						fn["name"] = safe
					}
				}
			}
			if m["role"] == "tool" {
				if safe, ok := theirs[fmt.Sprint(m["name"])]; ok {
					m["name"] = safe
				}
			}
		}
		if choice := asMap(chat["tool_choice"]); choice != nil {
			if fn := asMap(choice["function"]); fn != nil {
				if safe, ok := theirs[fmt.Sprint(fn["name"])]; ok {
					fn["name"] = safe
				}
			}
		}
	}
	return changed, names
}

func normalizeToolChoice(chat map[string]any) bool {
	raw, ok := chat["tool_choice"]
	if !ok {
		return false
	}
	if s, ok := raw.(string); ok {
		if strings.ToLower(strings.TrimSpace(s)) != "none" {
			return false
		}
		delete(chat, "tool_choice")
		delete(chat, "tools")
		delete(chat, "functions")
		return true
	}
	choice, ok := raw.(map[string]any)
	if !ok {
		delete(chat, "tool_choice")
		return true
	}
	typ := strings.ToLower(strings.TrimSpace(fmt.Sprint(choice["type"])))
	switch typ {
	case "none":
		delete(chat, "tool_choice")
		delete(chat, "tools")
		delete(chat, "functions")
	case "auto", "required":
		chat["tool_choice"] = typ
	case "function":
		fn := asMap(choice["function"])
		name := ""
		if fn != nil {
			name = strings.TrimSpace(fmt.Sprint(fn["name"]))
		}
		if name == "" {
			name = "auto"
		}
		chat["tool_choice"] = name
	default:
		delete(chat, "tool_choice")
	}
	return true
}

// systemOn applies the OpenAI-client spellings WorkBuddy's endpoint accepts.
func systemOn(chat map[string]any) bool {
	msgs, ok := chat["messages"].([]any)
	if !ok || len(msgs) == 0 {
		return false
	}
	var changed bool
	msgs, changed = unflagMessages(msgs)
	chat["messages"] = msgs
	if v, ok := chat["max_completion_tokens"]; ok {
		if _, exists := chat["max_tokens"]; !exists {
			chat["max_tokens"] = v
		}
		delete(chat, "max_completion_tokens")
		changed = true
	}
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m == nil {
			continue
		}
		if m["role"] == "developer" {
			m["role"] = "system"
			changed = true
		}
		if commaPaused(m) {
			changed = true
		}
	}
	if asReasoning(msgs) {
		changed = true
	}
	model, _ := chat["model"].(string)
	if callTextFor(model, msgs) {
		changed = true
	}
	if first, _ := msgs[0].(map[string]any); first == nil || first["role"] != "system" {
		chat["messages"] = append([]any{map[string]any{"role": "system", "content": defaultSystem}}, msgs...)
		changed = true
	}
	return changed
}

// systemAsUser moves the system prompt into the first user message, for a
// refusal of its words as an unapproved channel.
func systemAsUser(chat map[string]any) bool {
	msgs, ok := chat["messages"].([]any)
	if !ok {
		return false
	}
	i := 0
	var lead []string
	for ; i < len(msgs); i++ {
		m, _ := msgs[i].(map[string]any)
		if m == nil || m["role"] != "system" {
			break
		}
		lead = append(lead, textOf(m["content"]))
	}
	said := strings.TrimSpace(strings.Join(lead, "\n\n"))
	rest := append([]any(nil), msgs[i:]...)
	changedRoles := false
	for j, raw := range rest {
		m, _ := raw.(map[string]any)
		if m != nil && m["role"] == "system" {
			copy := deepCopyMap(m)
			copy["role"] = "user"
			rest[j] = copy
			changedRoles = true
		}
	}
	moved := said != "" && said != defaultSystem
	if !moved && !changedRoles {
		return false
	}
	if moved {
		text := "<instructions>\n" + said + "\n</instructions>"
		at := -1
		for j, raw := range rest {
			m, _ := raw.(map[string]any)
			if m != nil && m["role"] == "user" {
				at = j
				break
			}
		}
		if at < 0 {
			rest = append([]any{map[string]any{"role": "user", "content": text}}, rest...)
		} else {
			m := rest[at].(map[string]any)
			switch content := m["content"].(type) {
			case string:
				m["content"] = text + "\n\n" + content
			case []any:
				m["content"] = append([]any{map[string]any{"type": "text", "text": text}}, content...)
			default:
				m["content"] = text
			}
		}
	}
	chat["messages"] = append([]any{map[string]any{"role": "system", "content": defaultSystem}}, rest...)
	return true
}

// replyAfterTools puts an empty assistant message between tool results and a
// trailing user message, for WorkBuddy AI's 11153.
func replyAfterTools(chat map[string]any) bool {
	msgs, ok := chat["messages"].([]any)
	if !ok || len(msgs) < 2 {
		return false
	}
	lastUser := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		m, _ := msgs[i].(map[string]any)
		if m == nil {
			continue
		}
		if m["role"] == "user" {
			lastUser = i
			break
		}
		if m["role"] != "system" {
			return false
		}
	}
	if lastUser <= 0 {
		return false
	}
	prev, _ := msgs[lastUser-1].(map[string]any)
	if prev == nil || prev["role"] != "tool" {
		return false
	}
	next := append([]any(nil), msgs[:lastUser]...)
	next = append(next, map[string]any{"role": "assistant", "content": ""})
	next = append(next, msgs[lastUser:]...)
	chat["messages"] = next
	return true
}

func withoutThinking(chat map[string]any) bool {
	msgs, _ := chat["messages"].([]any)
	dropped := false
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m == nil || m["role"] != "assistant" {
			continue
		}
		parts, ok := m["content"].([]any)
		if !ok {
			continue
		}
		var kept []any
		for _, p := range parts {
			if pm, _ := p.(map[string]any); pm != nil && pm["type"] == "thinking" {
				dropped = true
				continue
			}
			kept = append(kept, p)
		}
		if len(kept) == 0 {
			kept = []any{map[string]any{"type": "text", "text": ""}}
		}
		m["content"] = kept
	}
	return dropped
}

// ---- request -------------------------------------------------------------------

// preparedChat is a rewritten chat body and what the response needs.
type preparedChat struct {
	body   map[string]any
	raw    []byte
	names  map[string]string
	scope  string // extra_fields conversation scope
	signed int    // signatures hung back on the history
}

func withDefaultEffort(chat map[string]any, list []Model) bool {
	if _, ok := chat["reasoning_effort"]; ok {
		return false
	}
	if r, ok := chat["reasoning"].(map[string]any); ok {
		if _, ok := r["effort"]; ok {
			return false
		}
	}
	limit := 0
	switch v := chat["max_tokens"].(type) {
	case float64:
		limit = int(v)
	case json.Number:
		n, _ := v.Int64()
		limit = int(n)
	}
	if limit > 0 && limit <= smallBudget {
		return false
	}
	model, _ := chat["model"].(string)
	for _, m := range list {
		if m.ID == model && m.DefaultEffort != "" {
			chat["reasoning_effort"] = m.DefaultEffort
			return true
		}
	}
	return false
}

func prepareChat(raw []byte, list []Model, session string, creds Credentials, salt string, store *extraStore) (*preparedChat, error) {
	var chat map[string]any
	if err := json.Unmarshal(raw, &chat); err != nil {
		return nil, err
	}
	if chat == nil {
		return nil, fmt.Errorf("chat body is not an object")
	}
	systemOn(chat)
	_, names := fitTools(chat)
	normalizeToolChoice(chat)
	withDefaultEffort(chat, list)
	model, _ := chat["model"].(string)
	scope := extraScope(chat, session, creds, model, salt)
	signed := 0
	if scope != "" {
		signed = store.fieldsOn(chat, scope)
	}
	out, err := json.Marshal(chat)
	if err != nil {
		return nil, err
	}
	return &preparedChat{body: chat, raw: out, names: names, scope: scope, signed: signed}, nil
}

func chatHeaders(creds Credentials) http.Header {
	h := signHeaders(creds)
	h.Set("X-Agent-Type", "main")
	h.Set("X-Agent-Runtime", siteRuntime)
	h.Set("Accept", "application/json")
	h.Set("Content-Type", "application/json")
	h.Set("X-Stainless-Retry-Count", "0")
	h.Set("X-Stainless-Timeout", "1200")
	h.Set("X-Stainless-Lang", "js")
	h.Set("X-Stainless-Package-Version", openAISDK)
	h.Set("X-Stainless-OS", sdkOS())
	h.Set("X-Stainless-Arch", sdkArch())
	h.Set("X-Stainless-Runtime", "node")
	h.Set("X-Stainless-Runtime-Version", nodeVer)
	return h
}

func sdkOS() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "MacOS"
	default:
		return "Linux"
	}
}

func sdkArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "arm64":
		return "arm64"
	case "386":
		return "x32"
	default:
		return runtime.GOARCH
	}
}

func gzipBody(raw []byte) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write(raw)
	_ = w.Close()
	return buf.Bytes()
}

// ---- response repair -------------------------------------------------------------

func tidyChunk(v map[string]any) bool {
	changed := false
	choices, _ := v["choices"].([]any)
	for _, raw := range choices {
		choice, _ := raw.(map[string]any)
		if choice == nil {
			continue
		}
		for _, key := range []string{"delta", "message"} {
			at, _ := choice[key].(map[string]any)
			if at == nil {
				continue
			}
			if calls, ok := at["tool_calls"].([]any); ok && len(calls) == 0 {
				delete(at, "tool_calls")
				changed = true
			}
			if s, ok := at["reasoning_content"].(string); ok && s == "" {
				delete(at, "reasoning_content")
				changed = true
			}
			if call, ok := at["function_call"].(map[string]any); ok {
				name, _ := call["name"].(string)
				args, _ := call["arguments"].(string)
				if name == "" && args == "" {
					delete(at, "function_call")
					changed = true
				}
			}
		}
		if s, ok := choice["finish_reason"].(string); ok && s == "" {
			choice["finish_reason"] = nil
			changed = true
		}
	}
	return changed
}

func namedBack(v map[string]any, names map[string]string) bool {
	if len(names) == 0 {
		return false
	}
	changed := false
	choices, _ := v["choices"].([]any)
	for _, raw := range choices {
		choice, _ := raw.(map[string]any)
		if choice == nil {
			continue
		}
		for _, key := range []string{"message", "delta"} {
			at, _ := choice[key].(map[string]any)
			if at == nil {
				continue
			}
			calls, _ := at["tool_calls"].([]any)
			for _, c := range calls {
				call, _ := c.(map[string]any)
				fn := asMap(call["function"])
				if fn == nil {
					continue
				}
				if original, ok := names[fmt.Sprint(fn["name"])]; ok {
					fn["name"] = original
					changed = true
				}
			}
		}
	}
	return changed
}

func tidyLine(line string, names map[string]string, tap *extraTap) string {
	if !strings.HasPrefix(line, "data:") {
		return line
	}
	data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if data == "" || data == "[DONE]" {
		return line
	}
	var v map[string]any
	if json.Unmarshal([]byte(data), &v) != nil {
		return line
	}
	if tap != nil {
		tap.chunk(v)
	}
	changed := tidyChunk(v)
	if namedBack(v, names) {
		changed = true
	}
	if !changed {
		return line
	}
	out, _ := json.Marshal(v)
	return "data: " + string(out)
}

// repaired wraps a successful chat response: SSE lines are mended and tool
// names restored; a JSON body is rewritten whole.
func repaired(res *http.Response, names map[string]string, scope string, store *extraStore) *http.Response {
	tap := store.tap(scope)
	contentType := res.Header.Get("Content-Type")
	jsonBody := strings.Contains(strings.ToLower(contentType), "json")
	sse := strings.Contains(strings.ToLower(contentType), "event-stream")
	if !jsonBody && !sse {
		return res
	}
	res.Header.Del("Content-Length")
	res.Header.Del("Content-Encoding")
	if jsonBody {
		raw, err := io.ReadAll(io.LimitReader(res.Body, maxBodyBytes))
		res.Body.Close()
		if err != nil {
			res.Body = io.NopCloser(bytes.NewReader(raw))
			return res
		}
		var v map[string]any
		if json.Unmarshal(raw, &v) == nil {
			if tap != nil {
				tap.chunk(v)
			}
			changed := tidyChunk(v)
			if namedBack(v, names) {
				changed = true
			}
			if changed {
				raw, _ = json.Marshal(v)
			}
		}
		tap.end()
		res.Body = io.NopCloser(bytes.NewReader(raw))
		return res
	}
	pr, pw := io.Pipe()
	src := res.Body
	go func() {
		defer pw.Close()
		reader := newLineReader(src)
		for {
			line, err := reader.next()
			if line != "" {
				if _, werr := pw.Write([]byte(tidyLine(line, names, tap) + "\n")); werr != nil {
					src.Close()
					tap.end()
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					_ = pw.CloseWithError(err)
				}
				src.Close()
				tap.end()
				return
			}
		}
	}()
	res.Body = pr
	return res
}

// lineReader splits on \n but keeps arbitrary chunk sizes.
type lineReader struct {
	r   io.Reader
	buf []byte
}

func newLineReader(r io.Reader) *lineReader { return &lineReader{r: r} }

func (l *lineReader) next() (string, error) {
	for {
		if i := bytes.IndexByte(l.buf, '\n'); i >= 0 {
			line := string(l.buf[:i])
			l.buf = l.buf[i+1:]
			return strings.TrimSuffix(line, "\r"), nil
		}
		chunk := make([]byte, 32<<10)
		n, err := l.r.Read(chunk)
		if n > 0 {
			l.buf = append(l.buf, chunk[:n]...)
			continue
		}
		if err != nil {
			if len(l.buf) > 0 {
				line := string(l.buf)
				l.buf = nil
				return line, io.EOF
			}
			return "", err
		}
	}
}

// ---- failure classification --------------------------------------------------

// FailureKind is why one account did not answer.
type FailureKind string

const (
	FailSignIn     FailureKind = "sign_in"
	FailRestricted FailureKind = "restricted"
	FailExhausted  FailureKind = "exhausted"
	FailRateLimit  FailureKind = "rate_limit"
	FailUnknown    FailureKind = "unknown"
	FailModelState FailureKind = "model_state"
)

// Failure is one account's refusal, as the service books it.
type Failure struct {
	Kind    FailureKind
	Status  int
	SignIn  string // expired | kept | renewed | ""
	ResetAt int64
	Model   string
}

func restrictedTextPattern() *regexp.Regexp {
	return regexp.MustCompile(`(?i)account has been restricted due to unusual activity|账号存在异常行为|帳號存在異常行為`)
}

func exhaustedTextPattern() *regexp.Regexp {
	return regexp.MustCompile(`(?i)credits exhausted|额度已用尽`)
}

func resetAtPattern() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:reset at|将在|将于)\s*(\d{4})-(\d{1,2})-(\d{1,2})[ T](\d{1,2}):(\d{2}):(\d{2})`)
}

func resetOffsetPattern() *regexp.Regexp {
	return regexp.MustCompile(`(?i)\b(?:UTC|GMT)\s*([+-])\s*(\d{1,2})(?::?(\d{2}))?\b`)
}

// codesOf collects structured error codes from every shape WorkBuddy uses.
func codesOf(body []byte) map[int]bool {
	out := map[int]bool{}
	var v map[string]any
	if json.Unmarshal(body, &v) != nil || v == nil {
		return out
	}
	add := func(x any) {
		switch n := x.(type) {
		case float64:
			out[int(n)] = true
		case string:
			if i, err := strconvAtoi(n); err == nil {
				out[i] = true
			}
		}
	}
	add(v["code"])
	if e, ok := v["error"].(map[string]any); ok {
		add(e["code"])
		add(e["internal_code"])
		if inner, ok := e["data"].(map[string]any); ok {
			add(inner["code"])
		}
	}
	if d, ok := v["data"].(map[string]any); ok {
		add(d["code"])
	}
	return out
}

func strconvAtoi(s string) (int, error) { return strconv.Atoi(strings.TrimSpace(s)) }

func resetAtOf(body []byte) int64 {
	at := resetAtPattern().FindSubmatch(body)
	off := resetOffsetPattern().FindSubmatch(body)
	if at == nil || off == nil {
		return 0
	}
	var minutes int
	fmt.Sscanf(string(off[2]), "%d", &minutes)
	minutes *= 60
	if len(off[3]) > 0 {
		var m int
		fmt.Sscanf(string(off[3]), "%d", &m)
		minutes += m
	}
	if minutes > 14*60 {
		return 0
	}
	var y, mo, d, h, mi, sec int
	fmt.Sscanf(string(at[1]), "%d", &y)
	fmt.Sscanf(string(at[2]), "%d", &mo)
	fmt.Sscanf(string(at[3]), "%d", &d)
	fmt.Sscanf(string(at[4]), "%d", &h)
	fmt.Sscanf(string(at[5]), "%d", &mi)
	fmt.Sscanf(string(at[6]), "%d", &sec)
	signed := minutes
	if string(off[1]) == "-" {
		signed = -minutes
	}
	when := time.Date(y, time.Month(mo), d, h, mi, sec, 0, time.UTC).UnixMilli() - int64(signed)*60000
	now := nowMillis()
	if when <= now || when-now > 7*24*3600*1000 {
		return 0
	}
	return when
}

func modelOfBody(body []byte) string {
	var v map[string]any
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	s, _ := v["model"].(string)
	return s
}

// classify says whether a response means "this account cannot take the
// request"; nil means the request itself is at fault and must not rotate.
func classify(status int, body []byte, model string) *Failure {
	codes := codesOf(body)
	signIn := ""
	switch {
	case status == 401:
		signIn = "kept"
		if strings.Contains(strings.ToLower(string(body)), "invalid_token") {
			signIn = "expired"
		}
		return &Failure{Kind: FailSignIn, Status: status, SignIn: signIn, Model: model}
	case status == 403:
		if codes[11140] || restrictedTextPattern().Match(body) {
			return &Failure{Kind: FailRestricted, Status: status, ResetAt: resetAtOf(body), Model: model}
		}
	case status == 429:
		kind := FailRateLimit
		if codes[14018] || exhaustedTextPattern().Match(body) {
			kind = FailExhausted
		}
		return &Failure{Kind: kind, Status: status, ResetAt: resetAtOf(body), Model: model}
	case status == 400:
		if codes[14018] || exhaustedTextPattern().Match(body) {
			return &Failure{Kind: FailExhausted, Status: status, ResetAt: resetAtOf(body), Model: model}
		}
		if codes[11133] {
			return &Failure{Kind: FailModelState, Status: status, Model: model}
		}
	case status >= 500 || status == 408:
		return &Failure{Kind: FailUnknown, Status: status, ResetAt: resetAtOf(body), Model: model}
	}
	return nil
}
