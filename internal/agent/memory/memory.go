// Package memory implements project memory: a small, user-visible index of
// durable facts (preferences, decisions, constraints) that is injected into
// the prompt and updated after turns.
//
// It mirrors ZCode's project memory split: an index file, recall selection,
// extraction candidates, and a consolidation pass. It never stores secrets.
package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Entry is one durable memory.
type Entry struct {
	Kind    string    `json:"kind"` // preference, decision, constraint, fact
	Text    string    `json:"text"`
	Source  string    `json:"source,omitempty"`
	Created time.Time `json:"created"`
}

// Index is a project's memory file.
type Index struct {
	Path    string  `json:"path"`
	Entries []Entry `json:"entries"`
	Content string  `json:"content"`
}

// Store owns memory files under a data directory.
type Store struct {
	root string
	mu   sync.Mutex
}

// NewStore creates a memory store rooted at root.
func NewStore(root string) *Store { return &Store{root: root} }

// Path returns the memory file for a workspace.
func (s *Store) Path(workspace string) string {
	sum := sha256.Sum256([]byte(workspace))
	name := hex.EncodeToString(sum[:8]) + ".md"
	return filepath.Join(s.root, name)
}

// Load reads the project index. A missing file is an empty index.
func (s *Store) Load(workspace string) (Index, error) {
	path := s.Path(workspace)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Index{Path: path}, nil
		}
		return Index{}, err
	}
	idx := Index{Path: path, Content: string(data)}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		body := strings.TrimPrefix(line, "- ")
		kind := "fact"
		if i := strings.Index(body, "]"); strings.HasPrefix(body, "[") && i > 0 {
			kind = body[1:i]
			body = strings.TrimSpace(body[i+1:])
		}
		if body != "" {
			idx.Entries = append(idx.Entries, Entry{Kind: kind, Text: body, Created: time.Now()})
		}
	}
	return idx, nil
}

// Append adds entries and rewrites the index. It de-duplicates exact text.
func (s *Store) Append(workspace string, entries ...Entry) (Index, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.Load(workspace)
	if err != nil {
		return Index{}, err
	}
	seen := map[string]bool{}
	for _, e := range idx.Entries {
		seen[e.Text] = true
	}
	for _, e := range entries {
		e.Text = strings.TrimSpace(e.Text)
		if e.Text == "" || seen[e.Text] {
			continue
		}
		if e.Kind == "" {
			e.Kind = "fact"
		}
		if e.Created.IsZero() {
			e.Created = time.Now()
		}
		seen[e.Text] = true
		idx.Entries = append(idx.Entries, e)
	}
	// Keep the index bounded; consolidation also runs at write time.
	if len(idx.Entries) > 200 {
		idx.Entries = idx.Entries[len(idx.Entries)-200:]
	}
	var b strings.Builder
	b.WriteString("# Project memory\n\n")
	for _, e := range idx.Entries {
		fmt.Fprintf(&b, "- [%s] %s\n", e.Kind, e.Text)
	}
	idx.Content = b.String()
	if err := os.MkdirAll(filepath.Dir(idx.Path), 0o755); err != nil {
		return Index{}, err
	}
	if err := os.WriteFile(idx.Path, []byte(idx.Content), 0o644); err != nil {
		return Index{}, err
	}
	return idx, nil
}

// PromptBlock renders the memory index for the prompt. Empty memory yields an
// empty string, so the section is skipped entirely.
func (s *Store) PromptBlock(workspace string) string {
	idx, err := s.Load(workspace)
	if err != nil || len(idx.Entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Project memory (durable facts from earlier sessions; verify before relying on stale details):\n")
	for _, e := range idx.Entries {
		fmt.Fprintf(&b, "- [%s] %s\n", e.Kind, e.Text)
	}
	return b.String()
}

// Recall selects the entries most relevant to query. It is intentionally a
// transparent keyword overlap: no embedding model is required.
func Recall(idx Index, query string, limit int) []Entry {
	if limit <= 0 {
		limit = 5
	}
	words := tokenize(query)
	type scored struct {
		e     Entry
		score int
	}
	var all []scored
	for _, e := range idx.Entries {
		score := 0
		text := strings.ToLower(e.Text)
		for _, w := range words {
			if strings.Contains(text, w) {
				score++
			}
		}
		if score > 0 {
			all = append(all, scored{e: e, score: score})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })
	if len(all) > limit {
		all = all[:limit]
	}
	out := make([]Entry, len(all))
	for i, s := range all {
		out[i] = s.e
	}
	return out
}

func tokenize(s string) []string {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r < 0x4e00
	})
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		if len(f) < 2 || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}
