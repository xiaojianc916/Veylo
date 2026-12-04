package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"poietica/internal/agent/providers"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

// taskTool is ZCode's Agent Task in miniature: a read-only subagent that
// investigates and returns a report without polluting the main thread.
func (e *Engine) taskTool() tools.Tool {
	return tools.Tool{
		Name: "agent_task",
		Description: "Delegate a focused, read-only investigation to a subagent. " +
			"It can read, list, search, diff and inspect git status, then returns a concise report. " +
			"Use it for broad codebase questions instead of doing every search in the main thread.",
		Safety:     domain.SafetyRead,
		ReadOnly:   true,
		SideEffect: "none",
		Permission: "task",
		Risk:       "low",
		MaxOutput:  32 << 10,
		Timeout:    5 * time.Minute,
		Parameters: tools.ParamSchema(map[string]any{
			"prompt": tools.Prop("string", "The investigation to perform. Be specific about what to find and report."),
		}, "prompt"),
		Run: func(ctx context.Context, raw json.RawMessage, env tools.Env) (string, error) {
			var args struct {
				Prompt string `json:"prompt"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			return e.runSubagent(ctx, strings.TrimSpace(args.Prompt), env)
		},
	}
}

func (e *Engine) runSubagent(ctx context.Context, task string, env tools.Env) (report string, err error) {
	if task == "" {
		return "", errors.New("prompt is required")
	}
	if env.Depth >= 1 {
		return "", errors.New("subagents cannot spawn subagents")
	}
	ctx, cancel := context.WithCancel(ctx)
	id := env.CallID
	if id == "" {
		id = domain.NewID("sa")
	}
	session := &SubagentSession{
		ID:             id,
		ParentThreadID: env.ThreadID,
		CallID:         env.CallID,
		Title:          subagentTitle(task),
		Task:           task,
		Status:         SubagentRunning,
		StartedAt:      time.Now(),
		cancel:         cancel,
	}
	e.startSubagent(session)
	defer func() {
		cancel()
		status := SubagentCompleted
		if err != nil {
			status = SubagentFailed
			if errors.Is(err, context.Canceled) {
				status = SubagentCancelled
			}
		}
		errText := ""
		if err != nil {
			errText = err.Error()
		}
		e.finishSubagent(session, status, errText)
	}()
	e.appendSubagentMessage(session, SubagentMessage{Role: "user", Text: task})

	profileID := env.ProfileID
	if roleID, ok := e.store.GetSetting("model_role.subagent"); ok && roleID != "" {
		profileID = roleID
	}
	profile, err := e.profileFor(domain.Thread{ProfileID: profileID})
	if err != nil {
		return "", fmt.Errorf("no model profile: %w", err)
	}
	client, err := e.newClient(profile)
	if err != nil {
		return "", err
	}

	var specs []providers.ToolSpec
	for _, t := range e.tools.List() {
		if !t.ReadOnly || t.Name == "agent_task" || t.Permission == "interaction" {
			continue
		}
		specs = append(specs, providers.ToolSpec{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}

	system := "You are a read-only research subagent of Poietica. " +
		"Investigate the workspace with the available read-only tools, then report findings concisely with file paths and line numbers. " +
		"Do not ask questions; you cannot modify files. If something is not found, say so plainly."
	if env.Workspace != "" {
		system += "\nWorkspace: " + env.Workspace
	}

	messages := []providers.Message{{Role: "user", Content: task}}
	const maxRounds = 10
	for round := 0; round < maxRounds; round++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		req := providers.Request{
			Model:       profile.Model,
			System:      system,
			Messages:    messages,
			Tools:       specs,
			MaxTokens:   minInt(e.maxTokens(profile), 4096),
			Temperature: profile.Temperature,
		}
		if estimateProviderTokens(messages) > 48000 {
			messages = compactProviderMessages(messages, 48000)
		}
		stream, streamErr := providers.StreamWithRetry(ctx, client, req)
		if streamErr != nil {
			return "", streamErr
		}
		text, calls, usage, streamErr := collectStream(ctx, stream)
		if streamErr != nil {
			return "", streamErr
		}
		if usage.Input > 0 || usage.Output > 0 {
			_ = e.store.RecordUsage(domain.UsageRecord{
				ThreadID: env.ThreadID, RunID: env.RunID, ProfileID: profile.ID,
				Model: profile.Model, Usage: usage, CreatedAt: domain.Now(),
			})
		}
		if strings.TrimSpace(text) != "" {
			e.appendSubagentMessage(session, SubagentMessage{Role: "assistant", Text: text})
		}
		messages = append(messages, providers.Message{Role: "assistant", Content: text, ToolCalls: calls})
		if len(calls) == 0 {
			if strings.TrimSpace(text) == "" {
				return "", errors.New("subagent returned an empty report")
			}
			return limit(text, 32<<10), nil
		}
		for _, call := range calls {
			tctx, toolCancel := context.WithTimeout(ctx, 2*time.Minute)
			result, callErr := e.tools.Execute(tctx, call.Name, json.RawMessage(call.Arguments), tools.Env{
				Workspace: env.Workspace,
				ThreadID:  env.ThreadID,
				ProfileID: env.ProfileID,
				RunID:     env.RunID,
				CallID:    call.ID,
				Depth:     env.Depth + 1,
			})
			toolCancel()
			status := "done"
			content := result
			if callErr != nil {
				status = "error"
				content = "Error: " + callErr.Error() + "\n" + result
			}
			e.appendSubagentMessage(session, SubagentMessage{
				Role: "tool", Text: limit(content, 8<<10), Tool: call.Name,
				CallID: call.ID, Status: status,
			})
			messages = append(messages, providers.Message{
				Role:       "tool",
				Content:    limit(content, 16<<10),
				ToolCallID: call.ID,
				Name:       call.Name,
			})
		}
	}
	return "", fmt.Errorf("subagent reached its %d-round limit", maxRounds)
}

func collectStream(ctx context.Context, stream <-chan providers.Event) (string, []providers.ToolCall, domain.Usage, error) {
	var text strings.Builder
	var usage domain.Usage
	type pending struct {
		index int
		id    string
		name  string
		args  strings.Builder
	}
	byIndex := map[int]*pending{}
	var order []int
	for ev := range stream {
		switch ev.Type {
		case providers.EventText:
			text.WriteString(ev.Text)
		case providers.EventToolCallStart:
			p := &pending{index: ev.Index, id: ev.ID, name: ev.Name}
			byIndex[ev.Index] = p
			order = append(order, ev.Index)
		case providers.EventToolCallDelta:
			if p := byIndex[ev.Index]; p != nil {
				p.args.WriteString(ev.ArgumentsDelta)
			}
		case providers.EventToolCallEnd:
			p := byIndex[ev.Index]
			if p == nil {
				p = &pending{index: ev.Index}
				byIndex[ev.Index] = p
				order = append(order, ev.Index)
			}
			if ev.ID != "" {
				p.id = ev.ID
			}
			if ev.Name != "" {
				p.name = ev.Name
			}
			if ev.ArgumentsDelta != "" {
				p.args.Reset()
				p.args.WriteString(ev.ArgumentsDelta)
			}
		case providers.EventUsage:
			if ev.Usage != nil {
				if ev.Usage.Input > usage.Input {
					usage.Input = ev.Usage.Input
				}
				if ev.Usage.Output > usage.Output {
					usage.Output = ev.Usage.Output
				}
			}
		case providers.EventError:
			return text.String(), nil, usage, ev.Err
		case providers.EventDone:
			// Providers close the channel after this.
		}
	}
	if err := ctx.Err(); err != nil {
		return text.String(), nil, usage, err
	}
	sort.Ints(order)
	calls := make([]providers.ToolCall, 0, len(order))
	for _, idx := range order {
		p := byIndex[idx]
		args := p.args.String()
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		calls = append(calls, providers.ToolCall{ID: p.id, Name: p.name, Arguments: args})
	}
	return text.String(), calls, usage, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
