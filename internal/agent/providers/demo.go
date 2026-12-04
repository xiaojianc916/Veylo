package providers

import (
	"context"
	"fmt"
	"strings"
	"time"

	"poietica/internal/domain"
)

// demoClient makes a fresh install useful without a key. It streams a local
// Markdown reply, and demonstrates the tool loop when asked to list files.
type demoClient struct{}

func (d *demoClient) Stream(ctx context.Context, req Request) (<-chan Event, error) {
	ch := make(chan Event, 64)
	go func() {
		defer close(ch)
		lastUser := ""
		var toolResult string
		for i := len(req.Messages) - 1; i >= 0; i-- {
			m := req.Messages[i]
			if m.Role == "tool" && toolResult == "" {
				toolResult = m.Content
			}
			if m.Role == "user" {
				lastUser = m.Content
				break
			}
		}
		lower := strings.ToLower(lastUser)
		wantsListing := strings.Contains(lower, "list files") ||
			strings.Contains(lower, "list the files") ||
			strings.Contains(lastUser, "列出文件") ||
			strings.Contains(lastUser, "看看文件")
		wantsPlan := hasTool(req.Tools, "submit_plan") &&
			(strings.Contains(lower, "plan") || strings.Contains(lastUser, "计划"))
		wantsAsk := hasTool(req.Tools, "ask_user") &&
			(strings.Contains(lower, "ask me") || strings.Contains(lastUser, "问我") || strings.Contains(lastUser, "提问"))
		wantsDelegate := hasTool(req.Tools, "agent_task") &&
			(strings.Contains(lower, "delegate") || strings.Contains(lastUser, "子代理") || strings.Contains(lastUser, "派一个"))

		if wantsDelegate && toolResult == "" {
			sleepCtx(ctx, 180*time.Millisecond)
			sendToolCall(ctx, ch, "agent_task", `{"prompt":"Survey the workspace and report which files define the shell and the dock."}`)
			finishUsage(ctx, ch, 40, 18)
			send(ctx, ch, Event{Type: EventDone})
			return
		}
		if wantsDelegate && toolResult != "" {
			reply := "子代理报告：\n\n" + limitForDemo(toolResult, 4000)
			streamWords(ctx, ch, reply)
			finishUsage(ctx, ch, len(lastUser)/4+10, len(reply)/4)
			send(ctx, ch, Event{Type: EventDone})
			return
		}
		if wantsPlan && toolResult == "" {
			sleepCtx(ctx, 180*time.Millisecond)
			sendToolCall(ctx, ch, "submit_plan", `{"title":"把工作区拆成可审阅的步骤","markdown":"1. Read the workspace structure.\n2. Add the missing settings page.\n3. Run the tests.\n4. Report the diff.","path":"plan.md"}`)
			finishUsage(ctx, ch, 40, 24)
			send(ctx, ch, Event{Type: EventDone})
			return
		}
		if wantsAsk && toolResult == "" {
			sleepCtx(ctx, 180*time.Millisecond)
			sendToolCall(ctx, ch, "ask_user", `{"header":"需要你决定","questions":[{"id":"scope","question":"这次先改哪一块？","options":[{"id":"ui","label":"界面"},{"id":"agent","label":"Agent"},{"id":"both","label":"两者都改"}],"allowOther":true,"otherLabel":"其他"},{"id":"tests","question":"要补测试吗？","options":[{"id":"yes","label":"要"},{"id":"no","label":"不用"}]}]}`)
			finishUsage(ctx, ch, 40, 30)
			send(ctx, ch, Event{Type: EventDone})
			return
		}
		if (wantsPlan || wantsAsk) && toolResult != "" {
			reply := "收到你的答复，我按这个继续。\n\n```json\n" + toolResult + "\n```"
			if wantsPlan && strings.Contains(strings.ToLower(toolResult), "approve") {
				reply = "计划已批准，我开始执行。"
			}
			streamWords(ctx, ch, reply)
			finishUsage(ctx, ch, len(lastUser)/4+10, len(reply)/4)
			send(ctx, ch, Event{Type: EventDone})
			return
		}

		if wantsListing && toolResult == "" {
			sleepCtx(ctx, 250*time.Millisecond)
			id := fmt.Sprintf("call_demo_%d", time.Now().UnixNano())
			send(ctx, ch, Event{Type: EventToolCallStart, Index: 0, ID: id, Name: "list_directory"})
			args := `{"path":"."}`
			send(ctx, ch, Event{Type: EventToolCallDelta, Index: 0, ArgumentsDelta: args})
			send(ctx, ch, Event{Type: EventToolCallEnd, Index: 0, ID: id, Name: "list_directory", ArgumentsDelta: args})
			finishUsage(ctx, ch, 40, 12)
			send(ctx, ch, Event{Type: EventDone})
			return
		}

		var reply string
		if wantsListing && toolResult != "" {
			lines := strings.Split(strings.TrimSpace(toolResult), "\n")
			if len(lines) > 18 {
				lines = append(lines[:18], "…")
			}
			reply = "Here is what is in the workspace right now:\n\n```\n" + strings.Join(lines, "\n") +
				"\n```\n\nThe listing came from the **`list_directory`** tool, so this demo also exercises " +
				"the real tool loop and approval path. Configure a provider in **Settings → Providers** " +
				"for a real model."
		} else {
			reply = "This is the **offline demo provider**, so no network request was made.\n\n" +
				"Poietica is running as a single Go binary with MyGo's Native UI — no Electron, no webview, " +
				"and no frontend build.\n\n" +
				"What works right now:\n\n" +
				"- **Streaming Markdown** with code highlighting and copy buttons\n" +
				"- **Tool calls** (`read_file`, `search_files`, `run_command`, …) with approvals\n" +
				"- **Runtime plugins** in JavaScript: tools, commands, events and native panels\n" +
				"- **Threads**: search, pin, archive, fork, export\n\n" +
				"Try asking *“list files”* to watch a tool call, or open **Settings → Providers** and add an " +
				"OpenAI-compatible or Anthropic key.\n\n" +
				"> Everything is stored locally in the app data directory."
		}
		streamWords(ctx, ch, reply)
		finishUsage(ctx, ch, len(lastUser)/4+30, len(reply)/4)
		send(ctx, ch, Event{Type: EventDone})
	}()
	return ch, nil
}

// streamWords slices the original reply so Markdown whitespace (code fences,
// blank lines, list markers) survives the simulated token stream.
func streamWords(ctx context.Context, ch chan<- Event, text string) {
	runes := []rune(text)
	const step = 8
	for i := 0; i < len(runes); i += step {
		end := min(i+step, len(runes))
		if !send(ctx, ch, Event{Type: EventText, Text: string(runes[i:end])}) {
			return
		}
		if !sleepCtx(ctx, 18*time.Millisecond) {
			return
		}
	}
}

func finishUsage(ctx context.Context, ch chan<- Event, in, out int) {
	send(ctx, ch, Event{Type: EventUsage, Usage: &domain.Usage{Input: in, Output: out}})
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func hasTool(specs []ToolSpec, name string) bool {
	for _, spec := range specs {
		if spec.Name == name {
			return true
		}
	}
	return false
}

func sendToolCall(ctx context.Context, ch chan<- Event, name, args string) {
	id := fmt.Sprintf("call_demo_%d", time.Now().UnixNano())
	send(ctx, ch, Event{Type: EventToolCallStart, Index: 0, ID: id, Name: name})
	send(ctx, ch, Event{Type: EventToolCallDelta, Index: 0, ArgumentsDelta: args})
	send(ctx, ch, Event{Type: EventToolCallEnd, Index: 0, ID: id, Name: name, ArgumentsDelta: args})
}

func limitForDemo(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return text[:max] + "\n…"
}
