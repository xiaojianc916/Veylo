package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"poietica/internal/agent/providers"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

// buildSystemPrompt composes the stable instructions for one run. It follows
// ZCode's layering: identity, environment, collaboration posture, workspace
// instructions (AGENTS.md), and any user additions.
func (e *Engine) buildSystemPrompt(t domain.Thread) string {
	var b strings.Builder
	b.WriteString("You are Poietica, a local AI coding agent running inside a native desktop workbench.\n")
	b.WriteString("You help the user understand and change their local projects.\n\n")
	fmt.Fprintf(&b, "Operating system: %s/%s.\n", runtime.GOOS, runtime.GOARCH)
	if t.Workspace != "" {
		fmt.Fprintf(&b, "Workspace: %s\n", t.Workspace)
		if runtime.GOOS == "windows" {
			b.WriteString("Shell commands run through cmd /C, non-interactively.\n")
		} else {
			b.WriteString("Shell commands run through /bin/sh -c, non-interactively.\n")
		}
	} else {
		b.WriteString("No workspace is selected; tools that need files will fail until the user picks a folder.\n")
	}
	b.WriteString("\nGuidelines:\n")
	b.WriteString("- Inspect before you change: read files and search the workspace first.\n")
	b.WriteString("- Use tools for facts about the machine; never invent file contents or command output.\n")
	b.WriteString("- Keep answers concise, in Markdown. Explain changes after making them.\n")
	b.WriteString("- Tool paths are relative to the workspace, and may not leave it.\n")
	b.WriteString("- If a tool is denied by the user, do not retry it unchanged; ask or choose another approach.\n")
	b.WriteString("- For a focused read-only investigation, delegate with the agent_task tool and report its findings.\n")

	if t.ApprovalMode == domain.ApprovalPlan {
		b.WriteString("\nThis thread is in PLAN mode. Do not modify any file or run mutating commands. ")
		b.WriteString("Use read-only tools to investigate, then present a concrete step-by-step plan and wait for the user.\n")
	}
	if t.Mode == domain.ModeGoal {
		fmt.Fprintf(&b, "\nThis thread is in GOAL mode. Keep working toward the goal until it is done: %s\n", t.Goal)
		b.WriteString("Report progress and ask only when a decision genuinely requires the user.\n")
	}

	if ws := strings.TrimSpace(t.Workspace); ws != "" {
		if data, err := os.ReadFile(filepath.Join(ws, "AGENTS.md")); err == nil && len(data) > 0 {
			if len(data) > 12<<10 {
				data = data[:12<<10]
			}
			b.WriteString("\nWorkspace instructions from AGENTS.md:\n")
			b.Write(data)
			b.WriteString("\n")
		}
	}

	if extra := strings.TrimSpace(e.systemExtra()); extra != "" {
		b.WriteString("\nAdditional user instructions:\n")
		b.WriteString(extra)
		b.WriteString("\n")
	}
	return b.String()
}

// buildProviderMessages converts stored messages into the provider-neutral
// conversation. Tool results become role "tool" messages with their call ID.
func (e *Engine) buildProviderMessages(msgs []domain.Message) []providers.Message {
	var out []providers.Message
	for _, m := range msgs {
		switch m.Role {
		case domain.RoleUser:
			text := m.Text()
			if text == "" {
				continue
			}
			out = append(out, providers.Message{Role: "user", Content: text})
		case domain.RoleAssistant:
			text := m.Text()
			var calls []providers.ToolCall
			for _, tc := range m.ToolCalls() {
				args := tc.Arguments
				if strings.TrimSpace(args) == "" {
					args = "{}"
				}
				calls = append(calls, providers.ToolCall{ID: tc.ID, Name: tc.Name, Arguments: args})
			}
			if text == "" && len(calls) == 0 {
				continue
			}
			out = append(out, providers.Message{Role: "assistant", Content: text, ToolCalls: calls})
		case domain.RoleTool:
			for _, p := range m.Parts {
				if p.Kind != domain.PartToolResult {
					continue
				}
				out = append(out, providers.Message{
					Role:       "tool",
					Content:    p.Text,
					ToolCallID: p.ToolCallID,
					Name:       p.ToolName,
				})
			}
		}
	}
	return out
}

// providerTools returns the current tool specs.
func (e *Engine) providerTools() []providers.ToolSpec {
	list := e.tools.List()
	out := make([]providers.ToolSpec, 0, len(list))
	for _, t := range list {
		out = append(out, providers.ToolSpec{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  t.Parameters,
		})
	}
	return out
}

// toolEnv is the environment tools run in.
func (e *Engine) toolEnv(t domain.Thread, runID string) tools.Env {
	return tools.Env{
		Workspace: t.Workspace,
		ThreadID:  t.ID,
		ProfileID: t.ProfileID,
		RunID:     runID,
	}
}

// EstimateTokens is a conservative token estimate for a stored conversation.
// It is used by the composer's context gauge; providers do not expose their
// tokenizer locally.
func EstimateTokens(msgs []domain.Message) int {
	var n int
	for _, m := range msgs {
		n += 8
		for _, p := range m.Parts {
			n += len([]rune(p.Text))/3 + 1
			if p.ToolCall != nil {
				n += len([]rune(p.ToolCall.Arguments))/3 + 8
			}
		}
	}
	return n
}

// compactForRequest converts stored messages and, when the estimated context
// exceeds the budget, applies ZCode-style microcompaction (old tool output
// becomes a placeholder) and then drops the oldest turns.
func (e *Engine) compactForRequest(msgs []domain.Message) []providers.Message {
	pm := e.buildProviderMessages(msgs)
	budget := e.settingInt(SettingContextBudget, 96000)
	if budget < 8000 {
		budget = 8000
	}
	return compactProviderMessages(pm, budget)
}

// compactProviderMessages bounds a provider conversation.
func compactProviderMessages(in []providers.Message, budget int) []providers.Message {
	if estimateProviderTokens(in) <= budget {
		return in
	}
	out := make([]providers.Message, len(in))
	copy(out, in)

	// 1. Replace older tool results with a short placeholder, keeping the
	// four most recent results verbatim.
	keep := 4
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].Role != "tool" {
			continue
		}
		if keep > 0 {
			keep--
			continue
		}
		if len(out[i].Content) > 400 {
			out[i].Content = fmt.Sprintf("[earlier tool output omitted to save context: %d bytes]", len(out[i].Content))
		}
	}
	if estimateProviderTokens(out) <= budget {
		return out
	}

	// 2. Drop whole user turns from the front, keeping the newest three.
	dropped := false
	for estimateProviderTokens(out) > budget {
		users := 0
		for _, m := range out {
			if m.Role == "user" {
				users++
			}
		}
		if users <= 3 {
			break
		}
		cut := 1
		for cut < len(out) && out[cut].Role != "user" {
			cut++
		}
		if cut >= len(out) {
			break
		}
		out = out[cut:]
		dropped = true
	}
	if dropped {
		out = append([]providers.Message{{
			Role:    "user",
			Content: "[Earlier conversation compacted to fit the context window.]",
		}}, out...)
	}

	// 3. Last resort: truncate every tool result hard and keep the tail.
	if estimateProviderTokens(out) > budget {
		for i := range out {
			if out[i].Role == "tool" && len(out[i].Content) > 2000 {
				out[i].Content = out[i].Content[:2000] + "\n… truncated"
			}
		}
	}
	for len(out) > 8 && estimateProviderTokens(out) > budget {
		out = out[1:]
		for len(out) > 0 && out[0].Role == "tool" {
			out = out[1:]
		}
	}
	return out
}

func estimateProviderTokens(msgs []providers.Message) int {
	n := 0
	for _, m := range msgs {
		n += 8 + len([]rune(m.Content))/3
		for _, c := range m.ToolCalls {
			n += 8 + len([]rune(c.Arguments))/3
		}
	}
	return n
}
