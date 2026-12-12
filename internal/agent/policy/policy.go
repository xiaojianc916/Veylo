// Rules match Targets (a command's argv, a normalized path, a host), never raw
// argument text, so a rule for "git status" cannot approve
// "rm -rf ~ ; git status".
package policy

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"veylo/internal/agent/tool"
	"veylo/internal/kit/errs"
)

type Mode uint8

const (
	ModePlan Mode = iota
	ModeAsk
	ModeAutoEdit
	ModeAuto
)

func (m Mode) String() string {
	switch m {
	case ModePlan:
		return "plan"
	case ModeAsk:
		return "ask"
	case ModeAutoEdit:
		return "autoedit"
	case ModeAuto:
		return "auto"
	}
	return "ask"
}

func ParseMode(s string) (Mode, error) {
	switch s {
	case "plan":
		return ModePlan, nil
	case "ask":
		return ModeAsk, nil
	case "autoedit":
		return ModeAutoEdit, nil
	case "auto":
		return ModeAuto, nil
	}
	return ModeAsk, errs.Newf(errs.ErrInvalid, "permission mode %q", s)
}

func (m Mode) Rank() int { return int(m) }

type Decision uint8

const (
	Allow Decision = iota
	Ask
	Deny
)

func (d Decision) String() string {
	switch d {
	case Allow:
		return "allow"
	case Ask:
		return "ask"
	}
	return "deny"
}

type Verdict struct {
	Decision Decision
	Source   string
	Rule     string
	Reason   string
}

type Action uint8

const (
	ActionAllow Action = iota
	ActionAsk
	ActionDeny
)

type Scope uint8

const (
	ScopeSession Scope = iota
	ScopeWorkspace
	ScopeUser
)

type Rule struct {
	ID      string
	Text    string
	Action  Action
	Scope   Scope
	Dialect string
}

type RuleStore interface {
	Rules(session, workspace string) ([]Rule, error)
	Add(session, workspace string, rule Rule) error
}

type Boundaries struct {
	WorkspaceRoot string
	Authorized    []string
	Protected     []string
	Sensitive     []string
}

type Input struct {
	Mode      Mode
	ToolName  string
	Plan      tool.Plan
	Rules     []Rule
	Bounds    Boundaries
	HookAllow bool
	HookAsk   bool
	HookDeny  bool
}

func Decide(in Input) Verdict {
	final := Verdict{Decision: Allow, Source: "mode"}

	// Hard boundaries apply first and cannot be widened.
	for _, t := range in.Plan.Targets {
		if t.Kind != tool.TargetPath {
			continue
		}
		abs := t.Value
		if !filepath.IsAbs(abs) && in.Bounds.WorkspaceRoot != "" {
			abs = filepath.Join(in.Bounds.WorkspaceRoot, abs)
		}
		abs = resolvePath(abs)
		if matchesAny(abs, in.Bounds.Sensitive) {
			final = stricter(final, Verdict{Decision: Deny, Source: "boundary", Reason: "path is a credential store"})
			continue
		}
		if outsideRoots(abs, in.Bounds.WorkspaceRoot, in.Bounds.Authorized) {
			final = stricter(final, Verdict{Decision: Ask, Source: "boundary", Reason: "path is outside the workspace"})
			continue
		}
		if in.Plan.Effects.Has(tool.EffectWrite) && matchesAny(abs, in.Bounds.Protected) {
			final = stricter(final, Verdict{Decision: Ask, Source: "boundary", Reason: "path is protected"})
		}
	}

	final = stricter(final, decideTargets(in))

	if final.Decision == Allow && final.Source == "rule" && hasDynamic(in.Plan.Targets) {
		final = Verdict{Decision: Ask, Source: "boundary", Reason: "the target cannot be determined statically"}
	}

	if in.HookDeny {
		return Verdict{Decision: Deny, Source: "hook", Reason: "a hook denied the call"}
	}
	if in.HookAsk {
		final = stricter(final, Verdict{Decision: Ask, Source: "hook", Reason: "a hook asked the user"})
	}
	if in.HookAllow && final.Decision == Ask && final.Source != "boundary" {
		final = Verdict{Decision: Allow, Source: "hook", Reason: "a user-level hook allowed the call"}
	}
	return final
}

func stricter(a, b Verdict) Verdict {
	if b.Decision > a.Decision {
		return b
	}
	return a
}

func hasAny(e, mask tool.Effects) bool { return e&mask != 0 }

func hasDynamic(targets []tool.Target) bool {
	for _, t := range targets {
		if t.Dynamic {
			return true
		}
	}
	return false
}

func decideTargets(in Input) Verdict {
	if len(in.Plan.Targets) == 0 {
		if v, matched := matchToolWide(in); matched {
			return v
		}
		return modeDefault(in)
	}
	out := Verdict{Decision: Allow, Source: "mode"}
	for _, target := range in.Plan.Targets {
		v, matched := matchTarget(in, target)
		if !matched {
			v = modeDefault(in)
		} else if target.Dynamic && v.Decision == Allow {
			v = Verdict{Decision: Ask, Source: "boundary", Reason: "dynamic target"}
		}
		out = stricter(out, v)
	}
	return out
}

func matchToolWide(in Input) (Verdict, bool) {
	out := Verdict{Decision: Allow, Source: "mode"}
	matched := false
	for _, r := range in.Rules {
		pat, err := ParseRule(r.Text)
		if err != nil || pat.TargetPattern != "" || !globEqual(pat.ToolPattern, in.ToolName) {
			continue
		}
		matched = true
		out = stricter(out, Verdict{Decision: actionDecision(r.Action), Source: "rule", Rule: r.ID})
	}
	return out, matched
}

func matchTarget(in Input, target tool.Target) (Verdict, bool) {
	out := Verdict{Decision: Allow, Source: "mode"}
	matched := false
	for _, r := range in.Rules {
		pat, err := ParseRule(r.Text)
		if err != nil {
			continue
		}
		if r.Dialect != "" && in.Plan.Dialect != "" && r.Dialect != in.Plan.Dialect {
			continue
		}
		if !globEqual(pat.ToolPattern, in.ToolName) {
			continue
		}
		if pat.TargetPattern != "" && !pat.MatchesTarget(target, in.Bounds.WorkspaceRoot) {
			continue
		}
		matched = true
		out = stricter(out, Verdict{Decision: actionDecision(r.Action), Source: "rule", Rule: r.ID})
	}
	return out, matched
}

func actionDecision(a Action) Decision {
	switch a {
	case ActionAllow:
		return Allow
	case ActionAsk:
		return Ask
	}
	return Deny
}

func modeDefault(in Input) Verdict {
	e := in.Plan.Effects
	d := func(dec Decision, reason string) Verdict {
		return Verdict{Decision: dec, Source: "mode", Reason: reason}
	}
	sideEffects := tool.EffectWrite | tool.EffectExec | tool.EffectNetwork |
		tool.EffectOutside | tool.EffectExternal | tool.EffectDestructive
	execAndBeyond := tool.EffectNetwork | tool.EffectOutside | tool.EffectExternal | tool.EffectDestructive
	switch in.Mode {
	case ModePlan:
		if e == 0 {
			// A plan that declares no effects is a control action: asking the
			// user, submitting a plan, maintaining the todo list, switching
			// modes. The tool contract forbids it from doing anything, so plan
			// mode must not deny the tools that make plan mode usable.
			return d(Allow, "plan mode: control action")
		}
		if e.Has(tool.EffectRead) && !hasAny(e, sideEffects) {
			return d(Allow, "plan mode: read-only")
		}
		if e.Has(tool.EffectExec) && !hasAny(e, execAndBeyond|tool.EffectWrite) &&
			len(in.Plan.Targets) > 0 && allExecTargetsReadOnly(in.Plan.Targets) {
			return d(Allow, "plan mode: read-only command")
		}
		return d(Deny, "plan mode: writes and side effects are denied")
	case ModeAsk:
		if e.Has(tool.EffectRead) && !hasAny(e, sideEffects) {
			return d(Allow, "ask mode: read-only")
		}
		return d(Ask, "ask mode")
	case ModeAutoEdit:
		if !hasAny(e, tool.EffectExec|tool.EffectNetwork|tool.EffectOutside|tool.EffectExternal|tool.EffectDestructive) &&
			hasAny(e, tool.EffectRead|tool.EffectWrite) {
			return d(Allow, "autoedit: reads and workspace writes")
		}
		return d(Ask, "autoedit: exec, network and outside changes ask")
	default:
		if hasAny(e, tool.EffectOutside|tool.EffectExternal|tool.EffectDestructive) {
			return d(Ask, "auto: outside, external and destructive changes ask")
		}
		return d(Allow, "auto")
	}
}

func allExecTargetsReadOnly(targets []tool.Target) bool {
	commands := 0
	for _, t := range targets {
		if t.Kind != tool.TargetCommand {
			continue
		}
		commands++
		if t.Dynamic || !t.ReadOnly {
			return false
		}
	}
	return commands > 0
}

// resolvePath follows symlinks as far as the path exists, so a link inside the
// workspace cannot smuggle a write outside it. A path that does not exist yet
// resolves its nearest existing parent and keeps the rest, which is what a
// create is about to do.
func resolvePath(abs string) string {
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return abs
	}
	return filepath.Join(resolvePath(parent), filepath.Base(abs))
}

func outsideRoots(abs, root string, authorized []string) bool {
	if root == "" {
		return false
	}
	root = resolvePath(root)
	abs = resolvePath(abs)
	if inside(abs, root) {
		return false
	}
	for _, a := range authorized {
		if a != "" && inside(abs, resolvePath(a)) {
			return false
		}
	}
	return true
}

func inside(abs, root string) bool {
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(filepath.Clean(strings.ReplaceAll(abs, "/", "\\")))
		root = strings.ToLower(filepath.Clean(strings.ReplaceAll(root, "/", "\\")))
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func matchesAny(abs string, protected []string) bool {
	for _, p := range protected {
		if p == "" {
			continue
		}
		if inside(abs, p) {
			return true
		}
	}
	return false
}

func ValidateRule(r Rule) error {
	if r.ID == "" || r.Text == "" {
		return errs.Newf(errs.ErrInvalid, "rule needs an ID and text")
	}
	if _, err := ParseRule(r.Text); err != nil {
		return err
	}
	if r.Scope == ScopeWorkspace && r.Action == ActionAllow {
		return errs.Newf(errs.ErrDenied, "workspace rules may only deny or ask")
	}
	return nil
}

func (v Verdict) Describe() string {
	switch v.Source {
	case "rule":
		return fmt.Sprintf("rule %s", v.Rule)
	case "boundary":
		return v.Reason
	case "hook":
		return v.Reason
	}
	return v.Reason
}
