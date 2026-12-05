package skills

import (
	"context"
	"encoding/json"
	"errors"

	"poietica/internal/domain"
	"poietica/internal/tools"
)

// Tool returns the read-only `skill` tool. Loading a skill only adds its
// instructions to the conversation; it cannot execute anything.
func Tool(reg *Registry) tools.Tool {
	return tools.Tool{
		Name: "skill",
		Description: "Load the full instructions of a prompt skill by name. " +
			"Use it when the user invokes /<skill-name> or when a listed skill clearly applies. " +
			"Never guess a skill name that is not listed.",
		Safety: domain.SafetyRead, ReadOnly: true, SideEffect: "none",
		Permission: "read", Risk: "low",
		Parameters: tools.ParamSchema(map[string]any{
			"name": tools.Prop("string", "The exact skill name from the available skills list."),
		}, "name"),
		Run: func(_ context.Context, raw json.RawMessage, _ tools.Env) (string, error) {
			var in struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return "", err
			}
			s, ok := reg.Get(in.Name)
			if !ok || !s.Enabled {
				return "", errors.New("unknown skill: " + in.Name)
			}
			return "# Skill: " + s.Name + "\n\n" + s.Content, nil
		},
	}
}
