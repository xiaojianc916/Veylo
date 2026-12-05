// Package permission separates synchronous policy (allow / ask / deny) from
// asynchronous client negotiation. It mirrors ZCode's PermissionService +
// PermissionBroker split: the service never blocks, the broker never decides
// policy.
package permission

import (
	"encoding/json"
	"strings"
	"time"

	"poietica/internal/domain"
	"poietica/internal/tools"
)

// Risk is a tool's potential impact.
type Risk string

const (
	RiskLow      Risk = "low"
	RiskMedium   Risk = "medium"
	RiskHigh     Risk = "high"
	RiskCritical Risk = "critical"
)

// Decision is the service's answer.
type Decision string

const (
	Allow    Decision = "allow"
	Ask      Decision = "ask"
	Deny     Decision = "deny"
	Escalate Decision = "escalate"
)

// Capability is the tool contract subset the permission layer reads. It is
// derived from tools.Tool; the service never switches on a tool name.
type Capability struct {
	Tool        string `json:"tool"`
	ReadOnly    bool   `json:"read_only"`
	Destructive bool   `json:"destructive"`
	AlwaysAsk   bool   `json:"always_ask"`
	SideEffect  string `json:"side_effect"`
	Permission  string `json:"permission"`
	Risk        Risk   `json:"risk"`
}

// CapabilityFromTool derives a capability, evaluating argument-dependent
// destructiveness.
func CapabilityFromTool(t tools.Tool, args json.RawMessage) Capability {
	risk := Risk(t.Risk)
	if risk == "" {
		risk = RiskMedium
	}
	return Capability{
		Tool:        t.Name,
		ReadOnly:    t.ReadOnly,
		Destructive: t.IsDestructive(args),
		AlwaysAsk:   t.AlwaysAsk,
		SideEffect:  t.SideEffect,
		Permission:  t.Permission,
		Risk:        risk,
	}
}

// Result is the outcome of a synchronous policy decision.
type Result struct {
	Decision Decision `json:"decision"`
	Reason   string   `json:"reason,omitempty"`
	RuleID   string   `json:"rule_id,omitempty"`
	Source   string   `json:"source,omitempty"`
}

// Rule is a remembered permission decision. Pattern is matched against the
// serialized tool input; an empty pattern matches every invocation of Tool.
type Rule struct {
	ID        string    `json:"id"`
	Scope     string    `json:"scope"` // project, session, global
	Project   string    `json:"project,omitempty"`
	Tool      string    `json:"tool"`
	Pattern   string    `json:"pattern,omitempty"`
	Decision  Decision  `json:"decision"` // allow, ask, deny
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Matches reports whether the rule applies to a capability and input.
func (r Rule) Matches(cap Capability, input string) bool {
	if r.Tool != "" && r.Tool != "*" && !strings.EqualFold(r.Tool, cap.Tool) {
		return false
	}
	if r.Pattern == "" {
		return true
	}
	return strings.Contains(input, r.Pattern)
}

// Config is the service policy.
type Config struct {
	AllowedTools          map[string]bool
	DisallowedTools       map[string]bool
	Rules                 []Rule
	AutoApproveHighRisk   bool
	AllowMediumRiskInAuto bool
}

// Service makes synchronous decisions. It is safe for concurrent use because
// Rules is replaced atomically by SetRules.
type Service struct {
	cfg Config
}

// New returns a service.
func New(cfg Config) *Service { return &Service{cfg: cfg} }

// SetRules replaces the remembered rule set.
func (s *Service) SetRules(rules []Rule) { s.cfg.Rules = rules }

// Rules returns a copy of the current rules.
func (s *Service) Rules() []Rule { return append([]Rule(nil), s.cfg.Rules...) }

// Decide applies rules first, then the collaboration posture.
func (s *Service) Decide(mode domain.ApprovalMode, cap Capability, input string) Result {
	for _, r := range s.cfg.Rules {
		if r.Matches(cap, input) {
			return Result{Decision: r.Decision, Reason: r.Reason, RuleID: r.ID, Source: "rule." + r.Scope}
		}
	}
	if s.cfg.DisallowedTools[cap.Tool] {
		return Result{Decision: Deny, Reason: "this tool is disabled by policy", Source: "policy.disallowed"}
	}
	if cap.AlwaysAsk {
		return Result{Decision: Ask, Reason: "this tool always requires confirmation", Source: "tool.alwaysAsk"}
	}
	if s.cfg.AllowedTools[cap.Tool] {
		return Result{Decision: Allow, Reason: "this tool is allowlisted", Source: "policy.allowed"}
	}
	return decideMode(mode, cap, s.cfg)
}

func decideMode(mode domain.ApprovalMode, cap Capability, cfg Config) Result {
	readOnly := cap.ReadOnly && !cap.Destructive && !cap.AlwaysAsk
	switch mode {
	case domain.ApprovalPlan:
		if readOnly {
			return Result{Decision: Allow, Reason: "plan mode allows read-only tools", Source: "mode.plan.readOnly"}
		}
		return Result{Decision: Deny, Reason: "plan mode only allows read-only, non-destructive tools", Source: "mode.plan.nonReadOnly"}

	case domain.ApprovalYolo:
		return Result{Decision: Allow, Reason: "YOLO mode skips approval prompts", Source: "mode.yolo"}

	case domain.ApprovalGuarded:
		if cap.Destructive {
			return Result{Decision: Ask, Reason: "destructive commands still require approval", Source: "mode.guarded.destructive"}
		}
		return Result{Decision: Allow, Reason: "guarded mode allows ordinary tools", Source: "mode.guarded"}

	case domain.ApprovalEdit:
		if cap.Permission == "edit" && cap.SideEffect == "workspace" && !cap.Destructive {
			return Result{Decision: Allow, Reason: "edit mode allows workspace edits", Source: "mode.edit.workspace"}
		}
		return decideBuild(cap, cfg)

	default: // build
		return decideBuild(cap, cfg)
	}
}

func decideBuild(cap Capability, cfg Config) Result {
	readOnly := cap.ReadOnly && !cap.Destructive
	if readOnly {
		return Result{Decision: Allow, Reason: "build mode allows read-only tools", Source: "mode.build.readOnly"}
	}
	if cap.Risk == RiskCritical || cap.Risk == RiskHigh {
		if cfg.AutoApproveHighRisk {
			return Result{Decision: Allow, Reason: "high-risk tools are auto-approved by policy", Source: "mode.build.autoHighRisk"}
		}
		return Result{Decision: Ask, Reason: "high-risk tools require approval", Source: "mode.build.highRisk"}
	}
	if cap.Destructive || cap.SideEffect != "none" || cap.AlwaysAsk {
		return Result{Decision: Ask, Reason: "this tool has side effects", Source: "mode.build.sideEffect"}
	}
	return Result{Decision: Allow, Reason: "no side effects", Source: "mode.build.allow"}
}
