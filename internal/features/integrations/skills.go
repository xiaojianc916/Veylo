package integrations

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"veylo/internal/base/db"
	"veylo/internal/kit/errs"
)

// Skill is one prompt skill discovered on disk. Skills are instructions, not
// executable plugins: the agent sees the catalog and loads a body on demand.
type Skill struct {
	Name        string
	Description string
	Path        string
	Source      string
	Tools       []string
	Enabled     bool
	Content     string
}

// ListSkills discovers user and workspace skills and applies enable state.
// Later roots override earlier ones, so .veylo wins over legacy folders.
func (m *Module) ListSkills(ctx context.Context, workspace string) ([]Skill, error) {
	states, err := m.skillStates(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]Skill{}
	for _, root := range m.skillRoots(workspace) {
		for _, skill := range loadSkillRoot(root.path, root.source) {
			skill.Enabled = true
			if enabled, ok := states[skill.Path]; ok {
				skill.Enabled = enabled
			}
			seen[skill.Name] = skill
		}
	}
	out := make([]Skill, 0, len(seen))
	for _, skill := range seen {
		out = append(out, skill)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a == b {
			return out[i].Path < out[j].Path
		}
		return a < b
	})
	return out, nil
}

// SetSkillEnabled stores a skill's enable state by absolute path.
func (m *Module) SetSkillEnabled(ctx context.Context, path string, enabled bool) error {
	if strings.TrimSpace(path) == "" {
		return errs.Newf(errs.ErrInvalid, "skill path is empty")
	}
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO integration_skill_state (path, enabled, updated_at)
		 VALUES (?, ?, ?)
		 ON CONFLICT(path) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at`,
		path, boolInt(enabled), time.Now().Unix())
	return db.Classify(err)
}

// Listing renders the catalog block the agent adds to its system prompt.
func (m *Module) Listing(workspace string) string {
	skills, err := m.ListSkills(context.Background(), workspace)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, skill := range skills {
		if !skill.Enabled {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("Available skills. When the user types /<skill-name>, load that exact skill; never guess a missing name.\n")
		}
		fmt.Fprintf(&b, "- %s: %s\n", skill.Name, skill.Description)
	}
	return b.String()
}

type skillRoot struct {
	path   string
	source string
}

func (m *Module) skillRoots(workspace string) []skillRoot {
	var out []skillRoot
	if user := m.userRoot("skills"); user != "" {
		out = append(out, skillRoot{path: user, source: "user"})
	}
	for _, base := range workspaceRoots(workspace) {
		out = append(out, skillRoot{path: filepath.Join(base, "skills"), source: "workspace"})
	}
	for _, root := range m.deps.ExtraSkillRoots {
		out = append(out, skillRoot{path: root, source: "plugin"})
	}
	return out
}

func (m *Module) skillStates(ctx context.Context) (map[string]bool, error) {
	rows, err := m.deps.DB.Read().QueryContext(ctx,
		`SELECT path, enabled FROM integration_skill_state`)
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var path string
		var enabled int
		if err := rows.Scan(&path, &enabled); err != nil {
			return nil, db.Classify(err)
		}
		out[path] = enabled != 0
	}
	return out, db.Classify(rows.Err())
}

// loadSkillRoot reads SKILL.md folders and flat *.md files under root.
func loadSkillRoot(root, source string) []Skill {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []Skill
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if entry.IsDir() {
			path := filepath.Join(root, name, "SKILL.md")
			raw := readFile(path)
			if raw == "" {
				continue
			}
			out = append(out, parseSkill(raw, path, name, source))
			continue
		}
		if !strings.HasSuffix(strings.ToLower(name), ".md") {
			continue
		}
		path := filepath.Join(root, name)
		raw := readFile(path)
		if raw == "" {
			continue
		}
		fallback := strings.TrimSuffix(name, filepath.Ext(name))
		out = append(out, parseSkill(raw, path, fallback, source))
	}
	return out
}

func parseSkill(raw, path, fallback, source string) Skill {
	fm := parseFrontmatter(raw)
	name := strings.TrimSpace(fm.Values["name"])
	if name == "" {
		name = fallback
	}
	return Skill{
		Name:        name,
		Description: strings.TrimSpace(fm.Values["description"]),
		Path:        path,
		Source:      source,
		Tools:       fm.list("tools"),
		Content:     fm.Body,
	}
}
