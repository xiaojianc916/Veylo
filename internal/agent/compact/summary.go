package compact

import (
	"fmt"
	"strings"

	"poietica/internal/agent/providers"
)

// SummarySystem is the compact summarizer's system prompt. It deliberately
// forbids tool calls: a summary step must not mutate the workspace.
const SummarySystem = `You are a context compaction summarizer. Read the conversation transcript and produce one summary that lets the coding agent continue the same task without the original messages.
Do not call tools. Output text only.
Cover, in this order:
- the user's explicit requests, constraints, and preferences;
- decisions already made, alternatives rejected, and current assumptions;
- files, symbols, interfaces, and data structures involved;
- errors, failed attempts, root causes, fixes, and user feedback;
- where the task stands now and the immediate next step;
- unfinished work and approaches that must not be repeated;
- environment, permission mode, and tool state that still matters.
Be concrete. Preserve file paths, commands, and error text. Do not invent facts.`

// SummaryPrompt builds the user prompt for a compaction request.
func SummaryPrompt(messages []providers.Message, maxChars int) string {
	if maxChars <= 0 {
		maxChars = 60000
	}
	var b strings.Builder
	b.WriteString("Summarize the following conversation for the agent's future context.\n\n")
	for _, m := range messages {
		line := formatMessage(m)
		if line == "" {
			continue
		}
		if b.Len()+len(line) > maxChars {
			b.WriteString("\n… transcript truncated for the summary request …\n")
			break
		}
		b.WriteString(line)
		b.WriteString("\n\n")
	}
	b.WriteString("Respond with an <analysis> block followed by a <summary> block.")
	return b.String()
}

func formatMessage(m providers.Message) string {
	role := m.Role
	if role == "" {
		role = "user"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%s]", role)
	if m.Name != "" {
		fmt.Fprintf(&b, " (%s)", m.Name)
	}
	b.WriteString("\n")
	if strings.TrimSpace(m.Content) != "" {
		b.WriteString(truncate(m.Content, 8000))
	}
	for _, c := range m.ToolCalls {
		fmt.Fprintf(&b, "\n<tool_call id=%q name=%q>%s</tool_call>", c.ID, c.Name, truncate(c.Arguments, 2000))
	}
	return strings.TrimSpace(b.String())
}

// CleanSummary extracts the model-visible summary from a summarizer reply.
// It follows ZCode's rules: strip the analysis block, unwrap the first summary
// block, and reject a tool-calling reply that never produced a summary.
func CleanSummary(text string, hadToolCalls bool) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if start := strings.Index(text, "<analysis>"); start >= 0 {
		if end := strings.Index(text[start:], "</analysis>"); end >= 0 {
			text = strings.TrimSpace(text[:start] + text[start+end+len("</analysis>"):])
		}
	}
	if start := strings.Index(text, "<summary>"); start >= 0 {
		rest := text[start+len("<summary>"):]
		if end := strings.Index(rest, "</summary>"); end >= 0 {
			rest = rest[:end]
		}
		text = strings.TrimSpace(rest)
	} else if hadToolCalls {
		return ""
	}
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "Summary:")
	text = strings.TrimPrefix(text, "summary:")
	return strings.TrimSpace(text)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "\n… truncated"
}
