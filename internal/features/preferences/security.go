package preferences

import (
	"encoding/json"
	"fmt"

	"veylo/internal/agent/policy"
)

// RuleSpec is one permission rule as stored in the settings value. The text is
// the policy syntax (`shell(git status)`); action is allow, ask or deny.
type RuleSpec struct {
	ID      string `json:"id,omitempty"`
	Text    string `json:"text"`
	Action  string `json:"action"`
	Dialect string `json:"dialect,omitempty"`
}

// ParseRules decodes a settings value into rule specs and validates each one.
// The setting is configuration, so a typo is reported instead of ignored.
func ParseRules(v any) ([]RuleSpec, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var specs []RuleSpec
	if err := json.Unmarshal(raw, &specs); err != nil {
		return nil, fmt.Errorf("rules must be a JSON list of {\"text\",\"action\"}: %w", err)
	}
	for i := range specs {
		specs[i].Text = NormalizeRuleText(specs[i].Text)
		switch specs[i].Action {
		case "allow", "ask", "deny":
		case "":
			return nil, fmt.Errorf("rule %q has no action", specs[i].Text)
		default:
			return nil, fmt.Errorf("rule %q: unknown action %q", specs[i].Text, specs[i].Action)
		}
		if _, err := policy.ParseRule(specs[i].Text); err != nil {
			return nil, fmt.Errorf("rule %q: %w", specs[i].Text, err)
		}
	}
	return specs, nil
}

// Rules returns the policy rules for the given specs. Workspace-sourced specs
// are marked ScopeWorkspace; the decision engine does not use the scope, but
// the approval card does.
func Rules(specs []RuleSpec, scope policy.Scope) []policy.Rule {
	out := make([]policy.Rule, 0, len(specs))
	for _, spec := range specs {
		r := policy.Rule{ID: spec.ID, Text: spec.Text, Scope: scope, Dialect: spec.Dialect}
		switch spec.Action {
		case "ask":
			r.Action = policy.ActionAsk
		case "deny":
			r.Action = policy.ActionDeny
		default:
			r.Action = policy.ActionAllow
		}
		if r.ID == "" {
			r.ID = "setting." + spec.Text
		}
		out = append(out, r)
	}
	return out
}

// TightenRules merges a workspace rule list into the user's. Adding deny and ask
// rules only narrows access; an allow rule would widen it, which needs trust and
// one explicit confirmation, so the caller is told.
func TightenRules(current, proposed any) (any, bool, error) {
	user, err := ParseRules(current)
	if err != nil {
		return nil, false, err
	}
	ws, err := ParseRules(proposed)
	if err != nil {
		return nil, false, err
	}
	relaxed := false
	for _, r := range ws {
		if r.Action == "allow" {
			relaxed = true
		}
	}
	return append(user, ws...), relaxed, nil
}

// HookSpec is one command hook as stored in the settings value.
type HookSpec struct {
	ID           string   `json:"id"`
	Events       []string `json:"events"`
	Command      []string `json:"command"`
	TimeoutMS    int      `json:"timeout_ms,omitempty"`
	FailureBlock bool     `json:"failure_block,omitempty"`
}

// ParseHooks decodes and validates a hook list. The event names are the hook
// package's contract; an unknown one is an error so a typo does not silently
// disable a check.
func ParseHooks(v any) ([]HookSpec, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var specs []HookSpec
	if err := json.Unmarshal(raw, &specs); err != nil {
		return nil, fmt.Errorf("hooks must be a JSON list of {\"id\",\"events\",\"command\"}: %w", err)
	}
	seen := map[string]bool{}
	for i := range specs {
		spec := &specs[i]
		if spec.ID == "" {
			return nil, fmt.Errorf("hook %d has no id", i+1)
		}
		if seen[spec.ID] {
			return nil, fmt.Errorf("hook %s is declared twice", spec.ID)
		}
		seen[spec.ID] = true
		if len(spec.Command) == 0 {
			return nil, fmt.Errorf("hook %s has no command", spec.ID)
		}
		if len(spec.Events) == 0 {
			return nil, fmt.Errorf("hook %s has no events", spec.ID)
		}
		for _, e := range spec.Events {
			if !validHookEvent(e) {
				return nil, fmt.Errorf("hook %s: unknown event %q", spec.ID, e)
			}
		}
	}
	return specs, nil
}

// TightenHooks appends workspace hooks to the user's. A hook can only tighten or
// inject context, so a workspace addition never widens access; the workspace's
// failure_block flag is dropped when the hooks are built, because only user
// hooks may block.
func TightenHooks(current, proposed any) (any, bool, error) {
	user, err := ParseHooks(current)
	if err != nil {
		return nil, false, err
	}
	ws, err := ParseHooks(proposed)
	if err != nil {
		return nil, false, err
	}
	return append(user, ws...), false, nil
}

func validHookEvent(name string) bool {
	switch name {
	case "SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PreCompact", "Stop":
		return true
	}
	return false
}

// NormalizeRuleText trims surrounding whitespace from a pasted rule.
func NormalizeRuleText(text string) string {
	for len(text) > 0 && (text[0] == ' ' || text[0] == '\t' || text[0] == '\n' || text[0] == '\r') {
		text = text[1:]
	}
	for len(text) > 0 {
		last := text[len(text)-1]
		if last != ' ' && last != '\t' && last != '\n' && last != '\r' {
			break
		}
		text = text[:len(text)-1]
	}
	return text
}
