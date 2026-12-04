package agent

import (
	"encoding/json"

	"poietica/internal/domain"
	"poietica/internal/tools"
)

// Behavior is a permission decision.
type Behavior string

const (
	BehaviorAllow Behavior = "allow"
	BehaviorAsk   Behavior = "ask"
	BehaviorDeny  Behavior = "deny"
)

// PermissionDecision is the outcome of the permission service for one tool
// call, modelled on ZCode's allow/ask/deny decisions.
type PermissionDecision struct {
	Behavior Behavior
	Reason   string
	RuleID   string
}

// Decide applies ZCode's collaboration postures to a tool invocation.
//
//	plan    read-only, non-destructive tools only
//	build   reads free; side effects ask
//	edit    workspace edits free; other side effects ask
//	yolo    ordinary tools free
//	guarded ordinary tools free; destructive invocations ask
func Decide(mode domain.ApprovalMode, tool tools.Tool, args json.RawMessage) PermissionDecision {
	destructive := tool.IsDestructive(args)
	readOnly := tool.ReadOnly && !destructive && !tool.AlwaysAsk

	if tool.AlwaysAsk {
		return PermissionDecision{BehaviorAsk, "this tool always requires confirmation", "tool.alwaysAsk"}
	}

	switch mode {
	case domain.ApprovalPlan:
		if readOnly {
			return PermissionDecision{BehaviorAllow, "plan mode allows read-only tools", "mode.plan.readOnly"}
		}
		return PermissionDecision{BehaviorDeny, "plan mode only allows read-only, non-destructive tools", "mode.plan.nonReadOnly"}

	case domain.ApprovalYolo:
		return PermissionDecision{BehaviorAllow, "YOLO mode skips approval prompts", "mode.yolo"}

	case domain.ApprovalGuarded:
		if destructive {
			return PermissionDecision{BehaviorAsk, "destructive commands still require approval", "mode.guarded.destructive"}
		}
		return PermissionDecision{BehaviorAllow, "guarded mode allows ordinary tools", "mode.guarded"}

	case domain.ApprovalEdit:
		if tool.Permission == "edit" && tool.SideEffect == "workspace" && !destructive {
			return PermissionDecision{BehaviorAllow, "edit mode allows workspace edits", "mode.edit.workspace"}
		}
		return decideBuild(tool, destructive, readOnly)

	default: // build
		return decideBuild(tool, destructive, readOnly)
	}
}

func decideBuild(tool tools.Tool, destructive, readOnly bool) PermissionDecision {
	if readOnly {
		return PermissionDecision{BehaviorAllow, "build mode allows read-only tools", "mode.build.readOnly"}
	}
	if tool.Risk == "critical" || tool.Risk == "high" {
		return PermissionDecision{BehaviorAsk, "high-risk tools require approval", "mode.build.highRisk"}
	}
	if destructive || tool.SideEffect != "none" || tool.AlwaysAsk {
		return PermissionDecision{BehaviorAsk, "this tool has side effects", "mode.build.sideEffect"}
	}
	return PermissionDecision{BehaviorAllow, "no side effects", "mode.build.allow"}
}
