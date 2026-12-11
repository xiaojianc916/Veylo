package policy_test

import (
	"path/filepath"
	"testing"

	"veylo/internal/agent/policy"
	"veylo/internal/agent/tool"
)

func cmdTarget(argv ...string) tool.Target {
	return tool.Target{Kind: tool.TargetCommand, Value: argv[0], Argv: argv}
}

func TestModeDefaults(t *testing.T) {
	cases := []struct {
		mode    policy.Mode
		effects tool.Effects
		want    policy.Decision
	}{
		{policy.ModePlan, tool.EffectRead, policy.Allow},
		{policy.ModePlan, tool.EffectWrite, policy.Deny},
		{policy.ModePlan, tool.EffectExec, policy.Deny},
		{policy.ModeAsk, tool.EffectRead, policy.Allow},
		{policy.ModeAsk, tool.EffectWrite, policy.Ask},
		{policy.ModeAsk, tool.EffectExec, policy.Ask},
		{policy.ModeAutoEdit, tool.EffectWrite, policy.Allow},
		{policy.ModeAutoEdit, tool.EffectExec, policy.Ask},
		{policy.ModeAuto, tool.EffectExec, policy.Allow},
		{policy.ModeAuto, tool.EffectExternal, policy.Ask},
		{policy.ModeAuto, tool.EffectOutside, policy.Ask},
		{policy.ModeAuto, tool.EffectDestructive, policy.Ask},
	}
	for _, c := range cases {
		in := policy.Input{Mode: c.mode, ToolName: "tool", Plan: tool.Plan{Effects: c.effects}}
		if got := policy.Decide(in).Decision; got != c.want {
			t.Errorf("%s %s = %s, want %s", c.mode, c.effects, got, c.want)
		}
	}
}

func TestPlanModeAllowsReadOnlyCommand(t *testing.T) {
	in := policy.Input{
		Mode:     policy.ModePlan,
		ToolName: "shell",
		Plan:     tool.Plan{Effects: tool.EffectExec, Targets: []tool.Target{{Kind: tool.TargetCommand, Argv: []string{"git", "status"}, ReadOnly: true}}},
	}
	if got := policy.Decide(in).Decision; got != policy.Allow {
		t.Fatalf("read-only command in plan mode = %s", got)
	}
	in.Plan.Targets[0].ReadOnly = false
	if got := policy.Decide(in).Decision; got != policy.Deny {
		t.Fatalf("write command in plan mode = %s", got)
	}
}

func TestRuleIsNotSubstringMatching(t *testing.T) {
	allowRule := policy.Rule{ID: "r1", Text: "shell(git status)", Action: policy.ActionAllow}
	plan := tool.Plan{
		Effects: tool.EffectExec,
		Targets: []tool.Target{cmdTarget("git", "status"), cmdTarget("rm", "-rf", "~")},
	}
	verdict := policy.Decide(policy.Input{
		Mode: policy.ModeAsk, ToolName: "shell", Plan: plan, Rules: []policy.Rule{allowRule},
	})
	if verdict.Decision != policy.Ask {
		t.Fatalf("combined command = %s, want ask", verdict.Decision)
	}
	// The exact command alone is allowed by the rule.
	plan.Targets = plan.Targets[:1]
	verdict = policy.Decide(policy.Input{
		Mode: policy.ModeAsk, ToolName: "shell", Plan: plan, Rules: []policy.Rule{allowRule},
	})
	if verdict.Decision != policy.Allow {
		t.Fatalf("exact command = %s", verdict.Decision)
	}
}

func TestPrefixAndWildcardRules(t *testing.T) {
	plan := tool.Plan{Effects: tool.EffectExec, Targets: []tool.Target{cmdTarget("git", "log", "--oneline", "-5")}}
	rule := policy.Rule{ID: "r", Text: "shell(git log *)", Action: policy.ActionAllow}
	if got := policy.Decide(policy.Input{Mode: policy.ModeAsk, ToolName: "shell", Plan: plan, Rules: []policy.Rule{rule}}).Decision; got != policy.Allow {
		t.Fatalf("prefix rule = %s", got)
	}
	plan.Targets[0] = cmdTarget("npm", "run", "test:unit")
	rule = policy.Rule{ID: "r", Text: "shell(npm run test:*)", Action: policy.ActionAllow}
	if got := policy.Decide(policy.Input{Mode: policy.ModeAsk, ToolName: "shell", Plan: plan, Rules: []policy.Rule{rule}}).Decision; got != policy.Allow {
		t.Fatalf("token wildcard rule = %s", got)
	}
}

func TestDenyBeatsAllowAndAsk(t *testing.T) {
	plan := tool.Plan{Effects: tool.EffectExec, Targets: []tool.Target{cmdTarget("git", "push", "--force")}}
	rules := []policy.Rule{
		{ID: "a", Text: "shell(git *)", Action: policy.ActionAllow},
		{ID: "b", Text: "shell(git push *)", Action: policy.ActionDeny},
	}
	if got := policy.Decide(policy.Input{Mode: policy.ModeAuto, ToolName: "shell", Plan: plan, Rules: rules}).Decision; got != policy.Deny {
		t.Fatalf("deny rule = %s", got)
	}
}

func TestPathGlobRule(t *testing.T) {
	plan := tool.Plan{Effects: tool.EffectWrite, Targets: []tool.Target{{Kind: tool.TargetPath, Value: "src/main.go"}}}
	rule := policy.Rule{ID: "r", Text: "edit(src/**)", Action: policy.ActionAllow}
	in := policy.Input{
		Mode: policy.ModeAsk, ToolName: "edit", Plan: plan,
		Rules:  []policy.Rule{rule},
		Bounds: policy.Boundaries{WorkspaceRoot: "/work"},
	}
	if got := policy.Decide(in).Decision; got != policy.Allow {
		t.Fatalf("src/** rule = %s", got)
	}
	plan.Targets[0].Value = "cmd/main.go"
	if got := policy.Decide(in).Decision; got != policy.Ask {
		t.Fatalf("outside glob = %s", got)
	}
}

func TestDynamicTargetCannotBeAllowedByRule(t *testing.T) {
	plan := tool.Plan{
		Effects: tool.EffectExec,
		Targets: []tool.Target{{Kind: tool.TargetCommand, Argv: []string{"git"}, Dynamic: true}},
	}
	rule := policy.Rule{ID: "r", Text: "shell(git*)", Action: policy.ActionAllow}
	got := policy.Decide(policy.Input{Mode: policy.ModeAuto, ToolName: "shell", Plan: plan, Rules: []policy.Rule{rule}})
	if got.Decision != policy.Ask {
		t.Fatalf("dynamic target = %s (%s)", got.Decision, got.Reason)
	}
}

func TestOutsideWorkspaceAsksEvenInAuto(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "outside", "file.txt")
	plan := tool.Plan{Effects: tool.EffectWrite, Targets: []tool.Target{{Kind: tool.TargetPath, Value: outside}}}
	got := policy.Decide(policy.Input{
		Mode: policy.ModeAuto, ToolName: "edit", Plan: plan,
		Bounds: policy.Boundaries{WorkspaceRoot: root},
	})
	if got.Decision != policy.Ask || got.Source != "boundary" {
		t.Fatalf("outside write = %s from %s", got.Decision, got.Source)
	}
}

func TestProtectedPathAsks(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	plan := tool.Plan{Effects: tool.EffectWrite, Targets: []tool.Target{{Kind: tool.TargetPath, Value: filepath.Join(gitDir, "config")}}}
	got := policy.Decide(policy.Input{
		Mode: policy.ModeAuto, ToolName: "edit", Plan: plan,
		Bounds: policy.Boundaries{WorkspaceRoot: root, Protected: []string{gitDir}},
	})
	if got.Decision != policy.Ask {
		t.Fatalf("protected write = %s", got.Decision)
	}
}

func TestSensitivePathDeniedEvenInAuto(t *testing.T) {
	root := t.TempDir()
	secretDir := filepath.Join(root, ".ssh")
	secret := filepath.Join(secretDir, "id_rsa")
	for _, effects := range []tool.Effects{tool.EffectRead, tool.EffectWrite} {
		plan := tool.Plan{Effects: effects, Targets: []tool.Target{{Kind: tool.TargetPath, Value: secret}}}
		got := policy.Decide(policy.Input{
			Mode: policy.ModeAuto, ToolName: "read", Plan: plan,
			Bounds: policy.Boundaries{WorkspaceRoot: root, Sensitive: []string{secretDir}},
		})
		if got.Decision != policy.Deny || got.Source != "boundary" {
			t.Fatalf("sensitive %v = %s from %s", effects, got.Decision, got.Source)
		}
	}
	// An allow rule cannot widen it.
	allow := policy.Rule{ID: "r", Text: "read(**)", Action: policy.ActionAllow}
	plan := tool.Plan{Effects: tool.EffectRead, Targets: []tool.Target{{Kind: tool.TargetPath, Value: secret}}}
	got := policy.Decide(policy.Input{
		Mode: policy.ModeAuto, ToolName: "read", Plan: plan, Rules: []policy.Rule{allow},
		Bounds: policy.Boundaries{WorkspaceRoot: root, Sensitive: []string{secretDir}},
	})
	if got.Decision != policy.Deny {
		t.Fatalf("rule widened a sensitive path: %s", got.Decision)
	}
}

func TestHookSemantics(t *testing.T) {
	allowRule := policy.Rule{ID: "r", Text: "shell(git status)", Action: policy.ActionAllow}
	plan := tool.Plan{Effects: tool.EffectExec, Targets: []tool.Target{cmdTarget("git", "status")}}
	base := policy.Input{Mode: policy.ModeAsk, ToolName: "shell", Plan: plan, Rules: []policy.Rule{allowRule}}

	in := base
	in.HookDeny = true
	if got := policy.Decide(in).Decision; got != policy.Deny {
		t.Fatalf("hook deny = %s", got)
	}
	in = base
	in.Rules = nil // mode says ask
	in.HookAllow = true
	if got := policy.Decide(in).Decision; got != policy.Allow {
		t.Fatalf("hook allow = %s", got)
	}
	// A hook cannot widen a hard boundary.
	root := t.TempDir()
	outside := policy.Input{
		Mode: policy.ModeAuto, ToolName: "edit",
		Plan:      tool.Plan{Effects: tool.EffectWrite, Targets: []tool.Target{{Kind: tool.TargetPath, Value: filepath.Join(filepath.Dir(root), "escaped.txt")}}},
		Bounds:    policy.Boundaries{WorkspaceRoot: root},
		HookAllow: true,
	}
	if got := policy.Decide(outside).Decision; got != policy.Ask {
		t.Fatalf("hook widened a boundary: %s", got)
	}
}

func TestRuleParsing(t *testing.T) {
	valid := []string{"shell(git status)", "edit(src/**)", "fetch(domain:*.github.com)", "mcp__github__*"}
	for _, text := range valid {
		if _, err := policy.ParseRule(text); err != nil {
			t.Errorf("ParseRule(%q): %v", text, err)
		}
	}
	invalid := []string{"", "shell(git status", "sh ell(x)", "(open)"}
	for _, text := range invalid {
		if _, err := policy.ParseRule(text); err == nil {
			t.Errorf("ParseRule(%q) succeeded", text)
		}
	}
}

func TestValidateRuleRejectsWorkspaceAllow(t *testing.T) {
	r := policy.Rule{ID: "r", Text: "shell(git status)", Action: policy.ActionAllow, Scope: policy.ScopeWorkspace}
	if err := policy.ValidateRule(r); err == nil {
		t.Fatal("workspace allow rule accepted")
	}
	r.Action = policy.ActionDeny
	if err := policy.ValidateRule(r); err != nil {
		t.Fatalf("workspace deny rule rejected: %v", err)
	}
}
