package conversation

import (
	"context"
	"fmt"
	"strings"

	"poietica/internal/agent/core"
	"poietica/internal/contract"
)

// Markdown renders a thread's transcript as Markdown for export.
func (m *Module) Markdown(ctx context.Context, id contract.ThreadID) (string, error) {
	thread, err := m.Thread(ctx, id)
	if err != nil {
		return "", err
	}
	sess, err := m.Session(ctx, id)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", thread.Title)
	if thread.Workspace != "" {
		fmt.Fprintf(&b, "Workspace: `%s`\n\n", thread.Workspace)
	}
	for _, msg := range sess.Snapshot().Messages {
		switch msg.Role {
		case core.RoleUser:
			b.WriteString("## User\n\n")
		case core.RoleAssistant:
			b.WriteString("## Assistant\n\n")
		default:
			continue
		}
		for _, part := range msg.Parts {
			switch part.Kind {
			case core.PartText:
				if text := strings.TrimSpace(part.Text); text != "" {
					b.WriteString(text)
					b.WriteString("\n\n")
				}
			case core.PartReasoning:
				if text := strings.TrimSpace(part.Text); text != "" {
					b.WriteString("<details><summary>Reasoning</summary>\n\n")
					b.WriteString(text)
					b.WriteString("\n\n</details>\n\n")
				}
			case core.PartToolCall:
				if part.Call == nil {
					continue
				}
				fmt.Fprintf(&b, "**Tool call:** `%s`\n\n```json\n%s\n```\n\n", part.Call.Name, part.Call.Args)
				if result := toolResult(msg, part.Call.ID); result != "" {
					fmt.Fprintf(&b, "```\n%s\n```\n\n", result)
				}
			}
		}
	}
	return b.String(), nil
}

func toolResult(msg core.Message, id core.CallID) string {
	for _, part := range msg.Parts {
		if part.Kind == core.PartToolResult && part.Result != nil && part.Result.CallID == id {
			var b strings.Builder
			for _, content := range part.Result.Content {
				if content.Kind == core.PartText {
					b.WriteString(content.Text)
				}
			}
			return b.String()
		}
	}
	return ""
}
