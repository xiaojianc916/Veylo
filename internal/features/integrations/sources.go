package integrations

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// Prompt-size caps: instructions are the bulk of the static block, the memory
// index is only a pointer.
const (
	maxInstructionBytes = 32 << 10
	maxMemoryIndexBytes = 8 << 10
)

// Static implements prompt.StaticSource: the stable blocks the agent adds to
// its system prompt for a workspace. Project instructions are plain text and
// load even in an untrusted folder, because they are prompt data, not code.
func (m *Module) Static(workspace string) []string {
	var out []string
	for _, path := range instructionPaths(workspace) {
		if text := clampText(readFile(path), maxInstructionBytes); strings.TrimSpace(text) != "" {
			out = append(out, "Project instructions ("+filepath.Base(path)+"):\n"+text)
		}
	}
	out = append(out, m.memoryIndexes(workspace)...)
	if catalog := m.agentCatalog(workspace); catalog != "" {
		out = append(out, catalog)
	}
	return out
}

// agentCatalog lists the subagents the task tool can start. Names and
// descriptions only: the definition's prompt belongs to the child session.
func (m *Module) agentCatalog(workspace string) string {
	agents := m.ListAgents(workspace)
	if len(agents) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Subagents available to the task tool:\n")
	for _, def := range agents {
		desc := strings.TrimSpace(def.Description)
		if desc == "" {
			desc = "no description"
		}
		fmt.Fprintf(&b, "- %s: %s\n", def.Name, desc)
	}
	return b.String()
}

// instructionPaths returns the project instruction files that exist, in
// precedence order: the workspace root first, then .veylo.
func instructionPaths(workspace string) []string {
	if strings.TrimSpace(workspace) == "" {
		return nil
	}
	var out []string
	for _, path := range []string{
		filepath.Join(workspace, "AGENTS.md"),
		filepath.Join(workspace, ".veylo", "AGENTS.md"),
	} {
		if strings.TrimSpace(readFile(path)) != "" {
			out = append(out, path)
		}
	}
	return out
}

// memoryIndexes reads the user and project MEMORY.md indexes. The index is
// what makes memory discoverable; the notes themselves are loaded with the
// memory tool.
func (m *Module) memoryIndexes(workspace string) []string {
	var out []string
	if user := m.userRoot("memory"); user != "" {
		if text := clampText(readFile(filepath.Join(user, "MEMORY.md")), maxMemoryIndexBytes); strings.TrimSpace(text) != "" {
			out = append(out, "User memory index:\n"+text)
		}
	}
	if strings.TrimSpace(workspace) != "" {
		path := filepath.Join(workspace, ".veylo", "memory", "MEMORY.md")
		if text := clampText(readFile(path), maxMemoryIndexBytes); strings.TrimSpace(text) != "" {
			out = append(out, "Project memory index:\n"+text)
		}
	}
	return out
}

// LoadSkill implements tool.SkillLoader. Only enabled skills load; a disabled
// skill is reported as missing, exactly as if it were not installed.
func (m *Module) LoadSkill(workspace, name string) (string, bool) {
	skills, err := m.ListSkills(context.Background(), workspace)
	if err != nil {
		return "", false
	}
	for _, skill := range skills {
		if !skill.Enabled {
			continue
		}
		if strings.EqualFold(skill.Name, strings.TrimSpace(name)) {
			return skill.Content, true
		}
	}
	return "", false
}

// SkillNames returns the enabled skill names, for the skill tool's "did you
// mean" hint. It is an optional extension of tool.SkillLoader.
func (m *Module) SkillNames(workspace string) []string {
	skills, err := m.ListSkills(context.Background(), workspace)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(skills))
	for _, skill := range skills {
		if skill.Enabled {
			out = append(out, skill.Name)
		}
	}
	return out
}

// clampText cuts a block at n bytes on a rune boundary and marks the cut.
func clampText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && s[cut]&0xc0 == 0x80 {
		cut--
	}
	return s[:cut] + "\n\n[truncated]"
}
