// Package subagent implements ZCode-style delegated agents: definitions,
// tool-pool policy, isolated sessions, foreground/background lifecycle,
// transcript mirroring, steering, and task notifications.
//
// The package owns lifecycle and policy. The actual nested model/tool loop is
// supplied through Runner, so subagent does not import the runtime (which
// imports subagent for the agent_task tool).
package subagent

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Definition is one agent type.
type Definition struct {
	AgentType       string   `json:"agent_type"`
	WhenToUse       string   `json:"when_to_use"`
	SystemPrompt    string   `json:"system_prompt"`
	Tools           []string `json:"tools,omitempty"` // "*" or names
	DisallowedTools []string `json:"disallowed_tools,omitempty"`
	ModelRole       string   `json:"model_role,omitempty"`
	PermissionMode  string   `json:"permission_mode,omitempty"` // inherit when empty
	MaxTurns        int      `json:"max_turns,omitempty"`
	Background      bool     `json:"background,omitempty"`
	ReadOnly        bool     `json:"read_only,omitempty"`
	InjectAgentsMD  bool     `json:"inject_agents_md,omitempty"`
	Isolation       string   `json:"isolation,omitempty"` // none, worktree, remote
	Source          string   `json:"source,omitempty"`    // built-in, user, project, plugin
	Skills          []string `json:"skills,omitempty"`
	MCPServers      []string `json:"mcp_servers,omitempty"`
}

// Registry holds agent definitions.
type Registry struct {
	mu   sync.RWMutex
	defs map[string]Definition
}

// NewRegistry returns a registry with the built-in agents.
func NewRegistry() *Registry {
	r := &Registry{defs: map[string]Definition{}}
	r.Add(BuiltinExplore())
	r.Add(BuiltinGeneralPurpose())
	return r
}

// Add inserts or replaces a definition.
func (r *Registry) Add(d Definition) {
	if strings.TrimSpace(d.AgentType) == "" {
		return
	}
	r.mu.Lock()
	r.defs[d.AgentType] = d
	r.mu.Unlock()
}

// Get returns a definition by type, case-insensitive.
func (r *Registry) Get(name string) (Definition, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if d, ok := r.defs[name]; ok {
		return d, true
	}
	for k, d := range r.defs {
		if strings.EqualFold(k, name) {
			return d, true
		}
	}
	return Definition{}, false
}

// List returns definitions sorted by type.
func (r *Registry) List() []Definition {
	r.mu.RLock()
	out := make([]Definition, 0, len(r.defs))
	for _, d := range r.defs {
		out = append(out, d)
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].AgentType < out[j].AgentType })
	return out
}

// Listing renders the model-facing agent selection block.
func (r *Registry) Listing() string {
	var b strings.Builder
	b.WriteString("Available subagent types:\n")
	for _, d := range r.List() {
		fmt.Fprintf(&b, "- %s: %s\n", d.AgentType, d.WhenToUse)
	}
	return b.String()
}

// BuiltinExplore is the read-only investigation agent.
func BuiltinExplore() Definition {
	return Definition{
		AgentType: "Explore",
		WhenToUse: "Read-only codebase investigation: locate files, trace call paths, and report findings with paths and line numbers.",
		SystemPrompt: "You are a read-only research subagent. Investigate the workspace with read-only tools, then report findings concisely with file paths and line numbers. " +
			"Do not ask questions and do not modify files. If something is not found, say so plainly.",
		Tools:          []string{"read_file", "list_directory", "search_files", "git_status", "git_diff", "run_command"},
		ModelRole:      "subagent",
		MaxTurns:       10,
		ReadOnly:       true,
		InjectAgentsMD: false,
		Source:         "built-in",
	}
}

// BuiltinGeneralPurpose is the general delegated agent.
func BuiltinGeneralPurpose() Definition {
	return Definition{
		AgentType: "general-purpose",
		WhenToUse: "Delegate a self-contained task that needs reading, searching, and possibly editing the workspace.",
		SystemPrompt: "You are a delegated coding subagent. Complete the task you were given, using the available tools. " +
			"Report what you did and what remains, with concrete paths. Do not spawn another subagent and do not ask the user questions.",
		Tools:           []string{"*"},
		DisallowedTools: []string{"agent_task", "ask_user", "submit_plan"},
		ModelRole:       "subagent",
		MaxTurns:        30,
		InjectAgentsMD:  true,
		Source:          "built-in",
	}
}
