package workbuddy

// WorkBuddy signs a reasoning block with an extra_fields object on some
// delta of a reply, and refuses (11159) a later turn that replays the thinking
// without that signature. Clients drop unknown fields, so the proxy keeps the
// signature by conversation, account and model, and hangs it back on the
// matching assistant message on the next turn. This is the old plugin's
// extra_fields store, ported.

import (
	"encoding/json"
	"strings"
	"sync"
)

const (
	extraTurnsMax = 2048
	extraCharsMax = 64 << 20
)

type extraTurn struct {
	extra     map[string]any
	reasoning string
	keys      []string
	size      int
}

// extraStore keeps reasoning signatures for one service instance. The salt
// separates this process's opaque ids from any other.
type extraStore struct {
	salt   string
	mu     sync.Mutex
	turns  map[int]*extraTurn
	index  map[string]int
	size   int
	nextID int
}

// newExtraStore returns an empty signature store for one service.
func newExtraStore(salt string) *extraStore {
	return &extraStore{salt: salt, turns: map[int]*extraTurn{}, index: map[string]int{}}
}

func mergeExtraFields(previous, incoming map[string]any) map[string]any {
	if incoming == nil {
		return previous
	}
	out := map[string]any{}
	for k, v := range previous {
		out[k] = v
	}
	for k, v := range incoming {
		cur, curOK := out[k].(map[string]any)
		next, nextOK := v.(map[string]any)
		if curOK && nextOK {
			merged := map[string]any{}
			for mk, mv := range cur {
				merged[mk] = mv
			}
			for mk, mv := range next {
				merged[mk] = mv
			}
			out[k] = merged
		} else {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *extraStore) extraAnchors(ids []string, text, reasoning string) []string {
	var out []string
	for _, id := range ids {
		if id != "" {
			out = append(out, "c:"+id)
		}
	}
	if len(out) == 0 && strings.TrimSpace(text) != "" {
		out = append(out, "t:"+hashID(s.salt, "extra-text", []string{strings.TrimSpace(text)}))
	}
	if len(out) == 0 && strings.TrimSpace(reasoning) != "" {
		out = append(out, "r:"+hashID(s.salt, "extra-reasoning", []string{strings.TrimSpace(reasoning)}))
	}
	return out
}

func (s *extraStore) forgetLocked(id int) {
	turn, ok := s.turns[id]
	if !ok {
		return
	}
	delete(s.turns, id)
	s.size -= turn.size
	for _, key := range turn.keys {
		if s.index[key] == id {
			delete(s.index, key)
		}
	}
}

func (s *extraStore) keep(scope string, extra map[string]any, ids []string, text, reasoning string) {
	if scope == "" || extra == nil {
		return
	}
	anchors := s.extraAnchors(ids, text, reasoning)
	if len(anchors) == 0 {
		return
	}
	raw, _ := json.Marshal(extra)
	size := len(reasoning) + len(raw)
	if size > extraCharsMax {
		return
	}
	keys := make([]string, 0, len(anchors))
	for _, anchor := range anchors {
		keys = append(keys, scope+"\n"+anchor)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	id := s.nextID
	for _, key := range keys {
		if was, ok := s.index[key]; ok {
			s.forgetLocked(was)
		}
	}
	s.turns[id] = &extraTurn{extra: extra, reasoning: reasoning, keys: keys, size: size}
	s.size += size
	for _, key := range keys {
		s.index[key] = id
	}
	for len(s.turns) > extraTurnsMax || s.size > extraCharsMax {
		oldest := int(^uint(0) >> 1)
		for turn := range s.turns {
			if turn < oldest {
				oldest = turn
			}
		}
		if oldest == int(^uint(0)>>1) {
			break
		}
		s.forgetLocked(oldest)
	}
}

// fieldsOn attaches stored signatures to assistant messages that lack one.
func (s *extraStore) fieldsOn(chat map[string]any, scope string) int {
	if scope == "" {
		return 0
	}
	msgs, _ := chat["messages"].([]any)
	if len(msgs) == 0 {
		return 0
	}
	attached := 0
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.turns) == 0 {
		return 0
	}
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m == nil || m["role"] != "assistant" {
			continue
		}
		if _, ok := m["extra_fields"].(map[string]any); ok {
			continue
		}
		var ids []string
		if calls, ok := m["tool_calls"].([]any); ok {
			for _, c := range calls {
				call, _ := c.(map[string]any)
				if id, ok := call["id"].(string); ok && id != "" {
					ids = append(ids, id)
				}
			}
		}
		said := ""
		if s, ok := m["reasoning"].(string); ok {
			said = s
		} else if s, ok := m["reasoning_content"].(string); ok {
			said = s
		}
		var chosen *extraTurn
		for _, anchor := range s.extraAnchors(ids, textOf(m["content"]), said) {
			if id, ok := s.index[scope+"\n"+anchor]; ok {
				if turn, ok := s.turns[id]; ok {
					chosen = turn
					break
				}
			}
		}
		if chosen == nil {
			continue
		}
		clone := map[string]any{}
		if raw, err := json.Marshal(chosen.extra); err == nil {
			_ = json.Unmarshal(raw, &clone)
		}
		m["extra_fields"] = clone
		if strings.TrimSpace(said) == "" && chosen.reasoning != "" {
			m["reasoning"] = chosen.reasoning
			delete(m, "reasoning_content")
		}
		attached++
	}
	return attached
}

// withoutExtraFields strips signatures from an assistant message history.
func withoutExtraFields(chat map[string]any) bool {
	msgs, _ := chat["messages"].([]any)
	changed := false
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		if m != nil && m["role"] == "assistant" {
			if _, ok := m["extra_fields"]; ok {
				delete(m, "extra_fields")
				changed = true
			}
		}
	}
	return changed
}

// extraScope names one conversation, account and model.
func extraScope(chat map[string]any, session string, creds Credentials, model, salt string) string {
	conv := conversationParts(chat, session)
	if len(conv) == 0 || model == "" {
		return ""
	}
	conversation := hashID(salt, "extra-conversation", conv)
	return hashID(salt, "extra", []string{PluginID, "|", scopeOf(creds), "|", model, "|", conversation})
}

// extraTap collects one reply's extra_fields as its chunks pass.
type extraTap struct {
	store     *extraStore
	scope     string
	extra     map[string]any
	reasoning string
	text      string
	ids       []string
	ended     bool
}

func (s *extraStore) tap(scope string) *extraTap {
	if scope == "" {
		return nil
	}
	return &extraTap{store: s, scope: scope}
}

func (t *extraTap) read(delta map[string]any) {
	if delta == nil {
		return
	}
	if fields, ok := delta["extra_fields"].(map[string]any); ok {
		t.extra = mergeExtraFields(t.extra, fields)
	}
	r := ""
	if s, ok := delta["reasoning_content"].(string); ok && s != "" {
		r = s
	} else if s, ok := delta["reasoning"].(string); ok {
		r = s
	}
	t.reasoning += r
	if s, ok := delta["content"].(string); ok {
		t.text += s
	}
	if calls, ok := delta["tool_calls"].([]any); ok {
		for _, c := range calls {
			call, _ := c.(map[string]any)
			if id, ok := call["id"].(string); ok && id != "" {
				found := false
				for _, have := range t.ids {
					if have == id {
						found = true
						break
					}
				}
				if !found {
					t.ids = append(t.ids, id)
				}
			}
		}
	}
}

func (t *extraTap) chunk(v map[string]any) {
	choices, _ := v["choices"].([]any)
	for _, raw := range choices {
		choice, _ := raw.(map[string]any)
		if choice == nil {
			continue
		}
		if idx, ok := choice["index"].(float64); ok && idx != 0 {
			continue
		}
		if delta, ok := choice["delta"].(map[string]any); ok {
			t.read(delta)
		}
		if msg, ok := choice["message"].(map[string]any); ok {
			t.read(msg)
		}
	}
}

func (t *extraTap) end() {
	if t == nil || t.ended {
		return
	}
	t.ended = true
	if t.extra != nil && t.store != nil {
		t.store.keep(t.scope, t.extra, t.ids, t.text, t.reasoning)
	}
}

func tapFromLine(tap *extraTap, line string) {
	if tap == nil {
		return
	}
	if !strings.HasPrefix(line, "data:") {
		return
	}
	data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if data == "" || data == "[DONE]" {
		return
	}
	var v map[string]any
	if json.Unmarshal([]byte(data), &v) == nil {
		tap.chunk(v)
	}
}
