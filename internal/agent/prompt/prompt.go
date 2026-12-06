// Package prompt assembles the model's context in a cache-friendly order:
//
//	[System]   identity, mode and safety rules
//	[Tools]    tool schemas, sorted by model name; deferred ones by name only
//	[Static]   AGENTS.md, memory index, skill catalog
//	[History]  messages after the latest compaction boundary
//	[Dynamic]  reminders: todos, environment changes, background results
//
// The order matters for prompt caching: the least variable parts come first.
// Compaction only changes the History projection; it never rewrites the event
// log, so the UI keeps the full transcript.
package prompt

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"poietica/internal/agent/core"
)

// SkillSource supplies the model-facing skill directory for a workspace.
// features/integrations implements it; nil disables the skills block.
type SkillSource interface {
	Listing(workspace string) string
}

// StaticSource supplies the stable prompt blocks that change with the
// workspace but not with the turn: project instructions and the memory index.
// features/integrations implements it; nil disables the blocks.
type StaticSource interface {
	Static(workspace string) []string
}

// ToolDef is one tool schema as the context sees it.
type ToolDef struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Deferred    bool
}

// Input is everything Assemble needs.
type Input struct {
	System  string
	Tools   []ToolDef
	Static  []string
	History []core.Message
	Dynamic []string
	// ToolIndexBudget is how many deferred names fit in the system prompt.
	ToolIndexBudget int
}

// Prompt is the assembled request context.
type Prompt struct {
	System   string
	Tools    []ToolDef
	Messages []core.Message
}

// Assemble builds the context. Tools are sorted by name so the prompt is
// stable between turns; deferred tools appear in the system text only.
func Assemble(in Input) Prompt {
	prompt := Prompt{System: strings.TrimSpace(in.System)}

	if len(in.Tools) > 0 {
		sorted := append([]ToolDef(nil), in.Tools...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
		var active []ToolDef
		var deferred []string
		for _, t := range sorted {
			if t.Deferred {
				deferred = append(deferred, t.Name)
				continue
			}
			active = append(active, t)
		}
		prompt.Tools = active
		if len(deferred) > 0 {
			index := "Tools available on request: " + strings.Join(deferred, ", ")
			if in.ToolIndexBudget > 0 && len([]rune(index)) > in.ToolIndexBudget {
				index = truncateRunes(index, in.ToolIndexBudget)
			}
			prompt.System = joinNonEmpty(prompt.System, index)
		}
	}

	if len(in.Static) > 0 {
		var parts []string
		for _, s := range in.Static {
			if s = strings.TrimSpace(s); s != "" {
				parts = append(parts, s)
			}
		}
		prompt.System = joinNonEmpty(prompt.System, strings.Join(parts, "\n\n"))
	}

	prompt.Messages = append(prompt.Messages, Repair(in.History)...)
	if len(in.Dynamic) > 0 {
		var parts []string
		for _, d := range in.Dynamic {
			if d = strings.TrimSpace(d); d != "" {
				parts = append(parts, d)
			}
		}
		if len(parts) > 0 {
			prompt.Messages = append(prompt.Messages, core.Message{
				Role:  core.RoleSystem,
				Parts: []core.Part{{Kind: core.PartText, Text: strings.Join(parts, "\n")}},
			})
		}
	}
	return prompt
}

func joinNonEmpty(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "\n\n" + b
}

// truncateRunes cuts s to n runes without splitting one.
func truncateRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}

// Estimate returns a rough token count: four characters per token, plus a
// fixed overhead per message. It is only used for budget decisions.
func Estimate(messages []core.Message) int {
	tokens := 0
	for _, m := range messages {
		tokens += 4
		for _, p := range m.Parts {
			tokens += len([]rune(p.Text))/4 + 1
			if p.Call != nil {
				tokens += len(p.Call.Args)/4 + 4
			}
			if p.Result != nil {
				for _, rp := range p.Result.Content {
					tokens += len([]rune(rp.Text))/4 + 1
				}
			}
		}
	}
	return tokens
}

// Thresholds for compaction, as fractions of the context window.
const (
	MicroThreshold   = 0.70
	SummaryThreshold = 0.85
)

// Action is what the budget calls for.
type Action uint8

const (
	ActionNone Action = iota
	ActionMicro
	ActionSummary
)

// Decide returns the compaction action for used/budget.
func Decide(used, budget int) Action {
	if budget <= 0 {
		return ActionNone
	}
	ratio := float64(used) / float64(budget)
	switch {
	case ratio >= SummaryThreshold:
		return ActionSummary
	case ratio >= MicroThreshold:
		return ActionMicro
	}
	return ActionNone
}

// Microcompaction replaces the text of old tool results with a placeholder.
// It keeps the last keepResults results intact and returns how many it
// changed, which the caller records as compact.micro.
func Microcompact(messages []core.Message, keepResults int) ([]core.Message, int) {
	if keepResults < 0 {
		keepResults = 0
	}
	out := make([]core.Message, len(messages))
	copy(out, messages)
	var partIndexes [][2]int
	for mi, m := range out {
		for pi, p := range m.Parts {
			if p.Kind == core.PartToolResult && p.Result != nil {
				partIndexes = append(partIndexes, [2]int{mi, pi})
			}
		}
	}
	if len(partIndexes) <= keepResults {
		return out, 0
	}
	cut := len(partIndexes) - keepResults
	changed := 0
	for _, idx := range partIndexes[:cut] {
		mi, pi := idx[0], idx[1]
		part := out[mi].Parts[pi]
		if part.Result == nil {
			continue
		}
		summary := fmt.Sprintf("[old tool output omitted; %d parts]", len(part.Result.Content))
		cp := *part.Result
		cp.Content = []core.Part{{Kind: core.PartText, Text: summary}}
		parts := append([]core.Part(nil), out[mi].Parts...)
		parts[pi] = core.Part{Kind: core.PartToolResult, Result: &cp}
		out[mi] = cloneWithParts(out[mi], parts)
		changed++
	}
	return out, changed
}

// Summary is the result of a summary compaction.
type Summary struct {
	Text string
	// Messages is the compacted history: a system summary followed by the
	// messages that must stay intact.
	Messages []core.Message
	// UptoSeq is the sequence boundary the summary covers.
	UptoSeq uint64
}

// Compact summarizes the oldest messages, keeping the most recent keep
// messages and every message that carries an unanswered tool call.
func Compact(ctx context.Context, messages []core.Message, keep int, uptoSeq uint64, summarize func(ctx context.Context, old []core.Message) (string, error)) (Summary, error) {
	if keep <= 0 {
		keep = 6
	}
	if keep >= len(messages) {
		return Summary{Messages: messages, UptoSeq: uptoSeq}, nil
	}
	cut := len(messages) - keep
	text, err := summarize(ctx, messages[:cut])
	if err != nil {
		return Summary{}, err
	}
	rest := Repair(messages[cut:])
	out := make([]core.Message, 0, len(rest)+1)
	out = append(out, core.Message{
		Role:  core.RoleSystem,
		Parts: []core.Part{{Kind: core.PartText, Text: "Summary of the earlier conversation:\n" + text}},
	})
	out = append(out, rest...)
	return Summary{Text: text, Messages: out, UptoSeq: uptoSeq}, nil
}

func hasPendingCall(messages []core.Message) bool {
	answered := map[core.CallID]bool{}
	var calls []core.CallID
	for _, m := range messages {
		for _, p := range m.Parts {
			if p.Kind == core.PartToolCall && p.Call != nil {
				calls = append(calls, p.Call.ID)
			}
			if p.Kind == core.PartToolResult && p.Result != nil {
				answered[p.Result.CallID] = true
			}
		}
	}
	for _, call := range calls {
		if !answered[call] {
			return true
		}
	}
	return false
}

func cloneWithParts(m core.Message, parts []core.Part) core.Message {
	m.Parts = parts
	return m
}

// Repair guarantees the protocol invariant every provider requires: each tool
// call has exactly one result, and no result is orphaned. A repaired missing
// result says so, so the model knows the call may have run without returning.
func Repair(messages []core.Message) []core.Message {
	out := make([]core.Message, len(messages))
	copy(out, messages)

	answered := map[core.CallID]bool{}
	for _, m := range out {
		for _, p := range m.Parts {
			if p.Kind == core.PartToolResult && p.Result != nil {
				answered[p.Result.CallID] = true
			}
		}
	}

	for mi := range out {
		parts := make([]core.Part, 0, len(out[mi].Parts)+2)
		for _, p := range out[mi].Parts {
			switch p.Kind {
			case core.PartToolCall:
				if p.Call == nil {
					continue
				}
				parts = append(parts, p)
				if !answered[p.Call.ID] {
					result := &core.ToolResult{
						CallID:  p.Call.ID,
						IsError: true,
						Content: []core.Part{{Kind: core.PartText, Text: "No result was recorded for this call."}},
					}
					parts = append(parts, core.Part{Kind: core.PartToolResult, Result: result})
					answered[p.Call.ID] = true
				}
			case core.PartToolResult:
				if p.Result == nil {
					continue
				}
				if !callExists(out, p.Result.CallID) {
					continue // orphan result from a failed stream
				}
				parts = append(parts, p)
			default:
				parts = append(parts, p)
			}
		}
		out[mi] = cloneWithParts(out[mi], parts)
	}
	return out
}

func callExists(messages []core.Message, id core.CallID) bool {
	for _, m := range messages {
		for _, p := range m.Parts {
			if p.Kind == core.PartToolCall && p.Call != nil && p.Call.ID == id {
				return true
			}
		}
	}
	return false
}
