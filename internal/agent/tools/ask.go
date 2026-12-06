package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"poietica/internal/agent/core"
	"poietica/internal/agent/tool"
)

func askSpec() tool.Spec {
	return tool.Spec{
		ID: "builtin/agent/ask_user", Title: "Ask the user",
		Description: "Ask the user a question when a decision cannot be inferred from the workspace. Use sparingly; propose options when the answer is a choice.",
		MaxEffects:  0,
		Schema:      askSchema(), MaxOutput: 16 << 10,
	}
}

func askSchema() json.RawMessage {
	return json.RawMessage(`{
		"type":"object",
		"required":["question","options"],
		"properties":{
			"question":{"type":"string","description":"The question to ask"},
			"options":{"type":"array","minItems":1,"maxItems":6,"items":{"type":"string"},"description":"The answers the user can choose from"}
		}
	}`)
}

// askTool asks a human. The interaction is recorded by the loop before the
// request, so an unanswered question survives a restart as a pending card.
type askTool struct{}

func (askTool) Spec() tool.Spec { return askSpec() }

func (askTool) Plan(_ context.Context, _ tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	if strings.TrimSpace(stringArg(m, "question")) == "" {
		return tool.Plan{}, fmt.Errorf("question is required")
	}
	if len(stringList(m, "options")) == 0 {
		return tool.Plan{}, fmt.Errorf("options are required: the user answers by choosing one")
	}
	return tool.Plan{}, nil
}

func (askTool) Run(ctx context.Context, env tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	req := core.QuestionRequest{
		Question: strings.TrimSpace(stringArg(m, "question")),
		Options:  stringList(m, "options"),
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("Cannot build the question: %v", err)), nil
	}
	if env.Interact == nil {
		return tool.ErrorResult("There is nobody to answer questions in this session."), nil
	}
	resp, err := env.Interact.Request(ctx, core.Interaction{
		Kind: core.InteractionQuestion, Payload: payload,
	})
	if err != nil {
		return tool.ErrorResult(fmt.Sprintf("The question could not be delivered: %v", err)), nil
	}
	if !resp.Answered {
		return tool.ErrorResult("The user did not answer the question. Continue with your best judgement or stop and explain what you need."), nil
	}
	var answer core.QuestionResponse
	if err := json.Unmarshal(resp.Data, &answer); err != nil {
		return tool.TextResult(string(resp.Data)), nil
	}
	if strings.TrimSpace(answer.Answer) == "" {
		return tool.ErrorResult("The user answered without text."), nil
	}
	return tool.TextResult("The user answered: " + answer.Answer), nil
}

// stringList reads a JSON array of strings.
func stringList(m map[string]any, key string) []string {
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}
