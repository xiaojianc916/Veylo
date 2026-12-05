package subagent

import (
	"sort"

	"poietica/internal/domain"
	"poietica/internal/tools"
)

// GlobalDeny is the tool set no subagent may use. Recursion and user
// interaction are excluded by construction, not by prompt.
var GlobalDeny = map[string]bool{
	"agent_task":   true,
	"ask_user":     true,
	"submit_plan":  true,
	"task_stop":    true,
	"send_message": true,
}

// Policy is the resolved tool pool and permission posture for one child.
type Policy struct {
	Allowed    map[string]bool
	Disallowed map[string]bool
	ReadOnly   bool
}

// NewPolicy resolves a definition into a policy.
func NewPolicy(def Definition) Policy {
	p := Policy{Allowed: map[string]bool{}, Disallowed: map[string]bool{}, ReadOnly: def.ReadOnly}
	all := false
	for _, name := range def.Tools {
		if name == "*" {
			all = true
			continue
		}
		p.Allowed[name] = true
	}
	if all {
		p.Allowed["*"] = true
	}
	for _, name := range def.DisallowedTools {
		p.Disallowed[name] = true
	}
	return p
}

// Allows reports whether the child may call tool.
func (p Policy) Allows(tool tools.Tool) bool {
	if GlobalDeny[tool.Name] || p.Disallowed[tool.Name] {
		return false
	}
	if tool.Permission == "interaction" {
		return false
	}
	if p.ReadOnly && (!tool.ReadOnly || tool.IsDestructive(nil)) {
		return false
	}
	if p.Allowed["*"] {
		return true
	}
	return p.Allowed[tool.Name]
}

// Filter returns the model-visible tool pool.
func (p Policy) Filter(list []tools.Tool) []tools.Tool {
	out := make([]tools.Tool, 0, len(list))
	for _, t := range list {
		if p.Allows(t) {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// PermissionMode resolves the child's posture. An explicit definition mode is
// honored except that a yolo child of a guarded parent is tightened to
// guarded: a child may not widen the parent's safety boundary.
func PermissionMode(parent domain.ApprovalMode, def Definition) domain.ApprovalMode {
	mode := parent
	if def.PermissionMode != "" {
		if m := domain.ApprovalMode(def.PermissionMode); m.Valid() {
			mode = m
		}
	}
	if parent == domain.ApprovalGuarded && (mode == domain.ApprovalYolo) {
		return domain.ApprovalGuarded
	}
	if parent == domain.ApprovalPlan {
		return domain.ApprovalPlan
	}
	return mode
}
