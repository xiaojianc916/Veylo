package prompt_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/prompt"
)

func user(text string) core.Message {
	return core.Message{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: text}}}
}

func assistant(text string) core.Message {
	return core.Message{Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartText, Text: text}}}
}

func call(name string) core.Message {
	c := core.ToolCall{ID: core.NewCallID(), Name: name, Args: json.RawMessage(`{}`)}
	return core.Message{Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartToolCall, Call: &c}}}
}

func result(id core.CallID, text string) core.Message {
	r := core.ToolResult{CallID: id, Content: []core.Part{{Kind: core.PartText, Text: text}}}
	return core.Message{Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartToolResult, Result: &r}}}
}

func TestAssemblyOrderAndToolSorting(t *testing.T) {
	p := prompt.Assemble(prompt.Input{
		System: "identity",
		Tools: []prompt.ToolDef{
			{Name: "zeta"},
			{Name: "alpha"},
			{Name: "deferred_tool", Deferred: true},
		},
		Static:  []string{"AGENTS.md"},
		History: []core.Message{user("hi")},
		Dynamic: []string{"todo: write tests"},
	})
	if !strings.HasPrefix(p.System, "identity") {
		t.Fatalf("system = %q", p.System)
	}
	if !strings.Contains(p.System, "AGENTS.md") {
		t.Fatal("static section missing")
	}
	if !strings.Contains(p.System, "deferred_tool") {
		t.Fatal("deferred tool index missing")
	}
	if len(p.Tools) != 2 || p.Tools[0].Name != "alpha" || p.Tools[1].Name != "zeta" {
		t.Fatalf("tools = %+v", p.Tools)
	}
	if len(p.Messages) != 2 || p.Messages[0].Role != core.RoleUser || p.Messages[1].Role != core.RoleSystem {
		t.Fatalf("messages = %+v", p.Messages)
	}
	if text := p.Messages[1].Parts[0].Text; !strings.Contains(text, "todo") {
		t.Fatalf("dynamic = %q", text)
	}
}

func TestRepairAddsMissingResult(t *testing.T) {
	callMsg := call("read")
	id := callMsg.Parts[0].Call.ID
	repaired := prompt.Repair([]core.Message{user("go"), callMsg})
	if len(repaired[1].Parts) != 2 {
		t.Fatalf("parts = %+v", repaired[1].Parts)
	}
	added := repaired[1].Parts[1]
	if added.Kind != core.PartToolResult || added.Result.CallID != id || !added.Result.IsError {
		t.Fatalf("added = %+v", added)
	}
}

func TestRepairDropsOrphanResult(t *testing.T) {
	orphan := result(core.NewCallID(), "stale")
	repaired := prompt.Repair([]core.Message{assistant("hi"), orphan})
	parts := repaired[1].Parts
	if len(parts) != 0 {
		t.Fatalf("orphan kept: %+v", parts)
	}
}

func TestDecideThresholds(t *testing.T) {
	if got := prompt.Decide(50, 100); got != prompt.ActionNone {
		t.Fatalf("50%% = %v", got)
	}
	if got := prompt.Decide(75, 100); got != prompt.ActionMicro {
		t.Fatalf("75%% = %v", got)
	}
	if got := prompt.Decide(90, 100); got != prompt.ActionSummary {
		t.Fatalf("90%% = %v", got)
	}
}

// TestDecideAtUsesConfiguredThresholds checks the settings override: the same
// usage picks a different action, and an invalid fraction falls back.
func TestDecideAtUsesConfiguredThresholds(t *testing.T) {
	if got := prompt.DecideAt(60, 100, 0.5, 0.65); got != prompt.ActionMicro {
		t.Fatalf("60%% with 50/65 = %v", got)
	}
	if got := prompt.DecideAt(70, 100, 0.5, 0.65); got != prompt.ActionSummary {
		t.Fatalf("70%% with 50/65 = %v", got)
	}
	if got := prompt.DecideAt(75, 100, 0, 0); got != prompt.ActionMicro {
		t.Fatalf("invalid thresholds 75%% = %v", got)
	}
}

func TestMicrocompactKeepsRecentResults(t *testing.T) {
	call1 := call("a")
	call2 := call("b")
	call3 := call("c")
	msgs := []core.Message{
		user("go"),
		call1, result(call1.Parts[0].Call.ID, "one"),
		call2, result(call2.Parts[0].Call.ID, "two"),
		call3, result(call3.Parts[0].Call.ID, "three"),
	}
	out, changed := prompt.Microcompact(msgs, 1)
	if changed != 2 {
		t.Fatalf("changed = %d", changed)
	}
	all := flatten(out)
	if !strings.Contains(all, "old tool output omitted") {
		t.Fatal("old result not replaced")
	}
	if !strings.Contains(all, "three") {
		t.Fatal("recent result was removed")
	}
	if strings.Contains(all, "one") || strings.Contains(all, "two") {
		t.Fatalf("old content kept: %s", all)
	}
	// The originals are untouched.
	if !strings.Contains(flatten(msgs), "one") {
		t.Fatal("Microcompact mutated its input")
	}
}

func TestCompactKeepsRecentAndSummary(t *testing.T) {
	var msgs []core.Message
	for i := 0; i < 10; i++ {
		msgs = append(msgs, user(string(rune('a'+i))))
	}
	summary, err := prompt.Compact(context.Background(), msgs, 4, 42, func(ctx context.Context, old []core.Message) (string, error) {
		if len(old) != 6 {
			t.Errorf("summarized %d messages, want 6", len(old))
		}
		return "earlier work", nil
	})
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if summary.UptoSeq != 42 {
		t.Fatalf("upto = %d", summary.UptoSeq)
	}
	if len(summary.Messages) != 5 {
		t.Fatalf("messages = %d", len(summary.Messages))
	}
	if !strings.Contains(summary.Messages[0].Parts[0].Text, "earlier work") {
		t.Fatal("summary missing")
	}
	if summary.Messages[1].Parts[0].Text != "g" {
		t.Fatalf("first kept = %q", summary.Messages[1].Parts[0].Text)
	}
}

func TestCompactWithoutSummarizerCosts(t *testing.T) {
	msgs := []core.Message{user("a"), user("b")}
	summary, err := prompt.Compact(context.Background(), msgs, 5, 1, func(context.Context, []core.Message) (string, error) {
		t.Fatal("summarizer called when nothing would be dropped")
		return "", nil
	})
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if len(summary.Messages) != 2 {
		t.Fatalf("messages = %+v", summary.Messages)
	}
}

func TestEstimateGrowsWithContent(t *testing.T) {
	small := prompt.Estimate([]core.Message{user("hi")})
	large := prompt.Estimate([]core.Message{user(strings.Repeat("x", 4000))})
	if large <= small {
		t.Fatalf("estimates: %d, %d", small, large)
	}
}

func flatten(messages []core.Message) string {
	var b strings.Builder
	for _, m := range messages {
		for _, p := range m.Parts {
			b.WriteString(p.Text)
			if p.Result != nil {
				for _, rp := range p.Result.Content {
					b.WriteString(rp.Text)
				}
			}
		}
	}
	return b.String()
}
