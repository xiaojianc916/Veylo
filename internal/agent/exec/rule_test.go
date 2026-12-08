package exec

import (
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/tool"
)

// TestRememberRuleKeepsTheShellDialect checks plan 7.1: an always-allow rule
// for a shell command is stored with the dialect it was parsed with, so POSIX
// argv text cannot authorize a PowerShell command.
func TestRememberRuleKeepsTheShellDialect(t *testing.T) {
	call := tool.Call{ID: core.NewCallID(), Name: "shell"}
	rule := ruleFromPlan(call, tool.Plan{
		Dialect: "posix",
		Targets: []tool.Target{{Kind: tool.TargetCommand, Argv: []string{"git", "status"}}},
	})
	if rule.Text != "shell(git status)" {
		t.Fatalf("text = %q", rule.Text)
	}
	if rule.Dialect != "posix" {
		t.Fatalf("dialect = %q", rule.Dialect)
	}
	if rule.Action != policy.ActionAllow || rule.Scope != policy.ScopeSession {
		t.Fatalf("rule = %+v", rule)
	}

	pathRule := ruleFromPlan(call, tool.Plan{
		Dialect: "posix",
		Targets: []tool.Target{{Kind: tool.TargetPath, Value: "a.txt"}},
	})
	if pathRule.Dialect != "" {
		t.Fatalf("a path rule carries a dialect: %+v", pathRule)
	}
}
