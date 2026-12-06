package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"poietica/internal/agent/core"
	"poietica/internal/agent/tool"
)

func planSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/agent/submit_plan", Title: "Submit plan",
		Description: "Present a plan for the user to approve before doing work. In plan mode, submit the plan instead of editing files.",
		MaxEffects:  0,
		Schema:      planSchema(), MaxOutput: 32 << 10,
	}
}

func planSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"required":["plan"],
		"properties":{
			"plan":{"type":"string","description":"The plan, as Markdown steps"}
		}
	}`)
}

// planTool hands a plan to the user. Approval unblocks the turn; rejection
// returns the feedback as a tool result so the model can revise.
type planTool struct{}

func (planTool) Spec() tool.Spec { return planSpec() }

func (planTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	if strings.TrimSpace(stringArg(m, "plan")) == "" {
		return tool.Plan{}, fmt.Errorf("plan is required")
	}
	return tool.Plan{}, nil
}

func (planTool) Run(ctx context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	text := strings.TrimSpace(stringArg(m, "plan"))
	payload, err := json.Marshal(core.PlanReviewRequest{Plan: text})
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot build the plan review: %v", err)), nil
	}
	if env.Interact == nil {
		return tool.ErrorResult("There is nobody to review the plan in this session."), nil
	}
	resp, err := env.Interact.Request(ctx, core.Interaction{
		Kind: core.InteractionPlanReview, Payload: payload,
	})
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("The plan could not be delivered: %v", err)), nil
	}
	var review core.PlanReviewResponse
	if resp.Answered && len(resp.Data) > 0 {
		_ = json.Unmarshal(resp.Data, &review)
	}
	if review.Approved {
		return tool.TextResult("The user approved the plan. Implement it now."), nil
	}
	feedback := strings.TrimSpace(review.Feedback)
	if feedback == "" {
		feedback = "no reason given"
	}
	return tool.TextResult("The user rejected the plan (" + feedback + "). Revise the plan and submit it again."), nil
}
