package integrations

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// Prompt-size caps, matching the plan's budget: instructions are the bulk of
// the static block, the memory index is only a pointer.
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
	for _, block := range m.memoryIndexes(workspace) {
		out = append(out, block)
	}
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
// precedence order: the workspace root first, then .poietica.
func instructionPaths(workspace string) []string {
	if strings.TrimSpace(workspace) == "" {
		return nil
	}
	var out []string
	for _, path := range []string{
		filepath.Join(workspace, "AGENTS.md"),
		filepath.Join(workspace, ".poietica", "AGENTS.md"),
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
		path := filepath.Join(workspace, ".poietica", "memory", "MEMORY.md")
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
