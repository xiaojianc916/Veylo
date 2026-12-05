// Package skills loads prompt skills from workspace and user directories and
// exposes them as a read-only `skill` tool plus a prompt listing. Skills are
// instructions, not executable plugins; runtime plugins remain a separate
// system.
package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Skill is one loaded prompt skill.
type Skill struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Path        string   `json:"path"`
	Source      string   `json:"source"`
	Content     string   `json:"content"`
	Tools       []string `json:"tools,omitempty"`
	Enabled     bool     `json:"enabled"`
}

// Registry holds loaded skills.
type Registry struct {
	mu     sync.RWMutex
	skills map[string]Skill
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{skills: map[string]Skill{}} }

// Add inserts or replaces a skill by name.
func (r *Registry) Add(s Skill) {
	if strings.TrimSpace(s.Name) == "" {
		return
	}
	r.mu.Lock()
	r.skills[s.Name] = s
	r.mu.Unlock()
}

// Remove deletes a skill.
func (r *Registry) Remove(name string) {
	r.mu.Lock()
	delete(r.skills, name)
	r.mu.Unlock()
}

// Get returns a skill.
func (r *Registry) Get(name string) (Skill, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.skills[name]
	return s, ok
}

// List returns enabled skills sorted by name.
func (r *Registry) List() []Skill {
	r.mu.RLock()
	out := make([]Skill, 0, len(r.skills))
	for _, s := range r.skills {
		if s.Enabled {
			out = append(out, s)
		}
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Listing renders the prompt block that tells the model which skills exist.
func (r *Registry) Listing() string {
	list := r.List()
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Available skills. When the user types /<skill-name>, load that exact skill; never guess a missing name.\n")
	for _, s := range list {
		fmt.Fprintf(&b, "- %s: %s\n", s.Name, s.Description)
	}
	return b.String()
}

// LoadDir loads every *.md file in dir as a skill. Missing dirs are ignored.
func (r *Registry) LoadDir(dir, source string) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	n := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		s := Parse(string(data), path, source)
		if s.Name == "" {
			s.Name = strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		}
		s.Enabled = true
		r.Add(s)
		n++
	}
	return n, nil
}

// LoadWorkspace loads the conventional skill roots under workspace.
func (r *Registry) LoadWorkspace(workspace string) (int, error) {
	total := 0
	for _, rel := range []string{".zcode/skills", ".agents/skills", ".claude/skills"} {
		n, err := r.LoadDir(filepath.Join(workspace, rel), "workspace")
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// Parse reads simple YAML frontmatter. Unknown keys are ignored; malformed
// frontmatter falls back to treating the whole file as content.
func Parse(raw, path, source string) Skill {
	s := Skill{Path: path, Source: source}
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---"); end >= 0 {
			header := text[4 : 4+end]
			s.Content = strings.TrimSpace(text[4+end+4:])
			for _, line := range strings.Split(header, "\n") {
				key, value, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				key = strings.TrimSpace(strings.ToLower(key))
				value = strings.Trim(strings.TrimSpace(value), `"'`)
				switch key {
				case "name":
					s.Name = value
				case "description":
					s.Description = value
				case "tools":
					for _, t := range strings.Split(value, ",") {
						if t = strings.TrimSpace(t); t != "" {
							s.Tools = append(s.Tools, t)
						}
					}
				}
			}
			return s
		}
	}
	s.Content = strings.TrimSpace(text)
	return s
}
