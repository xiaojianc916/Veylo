package integrations

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"poietica/internal/agent/subagent"
)

// AgentDefinition is one subagent type: the built-ins plus Markdown files from
// the user and workspace roots. The definition is prompt data; the runtime
// derives the child session and its tool policy from it.
type AgentDefinition struct {
	Name         string
	Description  string
	SystemPrompt string
	Source       string
	Path         string
	Model        string
	Mode         string
	Tools        []string
	Disallowed   []string
	MaxSteps     int
	ReadOnly     bool
	Background   bool
}

// ListAgents returns built-ins first, then user and workspace definitions.
// A later definition with the same name replaces the earlier one.
func (m *Module) ListAgents(workspace string) []AgentDefinition {
	seen := map[string]AgentDefinition{}
	for _, def := range subagent.NewRegistry().List() {
		seen[def.AgentType] = AgentDefinition{
			Name:         def.AgentType,
			Description:  def.WhenToUse,
			SystemPrompt: def.SystemPrompt,
			Source:       "built-in",
			Model:        def.ModelRole,
			Mode:         def.PermissionMode,
			Tools:        def.Tools,
			Disallowed:   def.DisallowedTools,
			MaxSteps:     def.MaxTurns,
			ReadOnly:     def.ReadOnly,
			Background:   def.Background,
		}
	}
	for _, root := range m.agentRoots(workspace) {
		for _, def := range loadAgentRoot(root.path, root.source) {
			seen[def.Name] = def
		}
	}
	out := make([]AgentDefinition, 0, len(seen))
	for _, def := range seen {
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a == b {
			return out[i].Path < out[j].Path
		}
		return a < b
	})
	return out
}

// Agent returns one definition by name.
func (m *Module) Agent(workspace, name string) (AgentDefinition, bool) {
	for _, def := range m.ListAgents(workspace) {
		if strings.EqualFold(def.Name, name) {
			return def, true
		}
	}
	return AgentDefinition{}, false
}

type agentRoot struct {
	path   string
	source string
}

func (m *Module) agentRoots(workspace string) []agentRoot {
	var out []agentRoot
	if user := m.userRoot("agents"); user != "" {
		out = append(out, agentRoot{path: user, source: "user"})
	}
	for _, base := range workspaceRoots(workspace) {
		out = append(out, agentRoot{path: filepath.Join(base, "agents"), source: "workspace"})
	}
	return out
}

func loadAgentRoot(root, source string) []AgentDefinition {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []AgentDefinition
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") ||
			!strings.HasSuffix(strings.ToLower(name), ".md") {
			continue
		}
		path := filepath.Join(root, name)
		raw := readFile(path)
		if raw == "" {
			continue
		}
		out = append(out, parseAgent(raw, path, strings.TrimSuffix(name, filepath.Ext(name)), source))
	}
	return out
}

func parseAgent(raw, path, fallback, source string) AgentDefinition {
	fm := parseFrontmatter(raw)
	name := strings.TrimSpace(fm.Values["name"])
	if name == "" {
		name = fallback
	}
	maxSteps := fm.int("max_steps")
	if maxSteps == 0 {
		maxSteps = fm.int("max_turns")
	}
	return AgentDefinition{
		Name:         name,
		Description:  strings.TrimSpace(fm.Values["description"]),
		SystemPrompt: fm.Body,
		Source:       source,
		Path:         path,
		Model:        strings.TrimSpace(fm.Values["model"]),
		Mode:         strings.TrimSpace(fm.Values["mode"]),
		Tools:        fm.list("tools"),
		Disallowed:   append(fm.list("disallowed_tools"), fm.list("disallowed-tools")...),
		MaxSteps:     maxSteps,
		ReadOnly:     fm.bool("read_only") || fm.bool("readonly"),
		Background:   fm.bool("background"),
	}
}
