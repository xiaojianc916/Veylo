package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"veylo/internal/agent/tool"
)

const (
	enterPlanDescription = "Enter plan mode: a read-only posture for exploring the codebase and designing an approach before any edit. Use it when the task is large or ambiguous enough that jumping straight to edits would be wasteful."
	exitPlanDescription  = "Exit plan mode after the plan is approved, returning to normal implementation. Only valid while the session is in plan mode; if the plan was already approved, continue implementing instead."
)

func enterPlanSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/agent/enter_plan_mode", Title: "Enter plan mode",
		Description: enterPlanDescription,
		MaxEffects:  0,
		Schema: json.RawMessage(`{
			"type":"object",
			"properties":{"reason":{"type":"string","description":"Why planning is needed before implementation"}},
			"additionalProperties":false
		}`),
		MaxOutput: 8 << 10,
	}
}

type enterPlanTool struct{}

func (enterPlanTool) Spec() tool.Spec { return enterPlanSpec() }

func (enterPlanTool) Plan(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
	return tool.Plan{}, nil
}

func (enterPlanTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	if env.SetMode == nil {
		return tool.ErrorResult("Plan mode is not available in this session."), nil
	}
	if current := currentMode(env); current == "plan" {
		return tool.TextResult("Already in plan mode. Explore and produce a plan; use ExitPlanMode when it is approved."), nil
	}
	if err := env.SetMode("plan"); err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot enter plan mode: %v", err)), nil
	}
	return tool.TextResult("Entered plan mode. Tool writes and shell side effects are denied until the plan is approved. Explore the workspace with read-only tools, then present the plan with SubmitPlan or ExitPlanMode."), nil
}

func exitPlanSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/agent/exit_plan_mode", Title: "Exit plan mode",
		Description: exitPlanDescription,
		MaxEffects:  0,
		Schema: json.RawMessage(`{
			"type":"object",
			"properties":{
				"plan":{"type":"string","description":"The approved plan, in Markdown"},
				"mode":{"type":"string","enum":["ask","autoedit","auto"],"description":"Permission posture to return to. Defaults to ask."}
			},
			"additionalProperties":false
		}`),
		MaxOutput: 16 << 10,
	}
}

type exitPlanTool struct{}

func (exitPlanTool) Spec() tool.Spec { return exitPlanSpec() }

func (exitPlanTool) Plan(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
	return tool.Plan{}, nil
}

func (exitPlanTool) Run(_ context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	if env.SetMode == nil {
		return tool.ErrorResult("Plan mode is not available in this session."), nil
	}
	if currentMode(env) != "plan" {
		return tool.ErrorResult("You are not in plan mode. This tool is only for exiting plan mode after writing a plan. If your plan was already approved, continue with implementation."), nil
	}
	m, _ := decodeArgs(call.Args)
	mode := aliasString(m, "mode")
	switch mode {
	case "", "ask":
		mode = "ask"
	case "autoedit", "auto":
	default:
		return tool.ErrorResult("mode must be ask, autoedit or auto"), nil
	}
	if err := env.SetMode(mode); err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot exit plan mode: %v", err)), nil
	}
	plan := strings.TrimSpace(aliasString(m, "plan"))
	message := "Exited plan mode with mode " + mode + ". Implement the approved plan now."
	if plan != "" {
		message = "Exited plan mode with mode " + mode + ". The approved plan is:\n\n" + plan + "\n\nImplement it now."
	}
	return tool.TextResult(message), nil
}

func currentMode(env tool.Env) string {
	if env.CurrentMode == nil {
		return ""
	}
	return env.CurrentMode()
}
