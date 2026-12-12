package prompt

import (
	"encoding/json"
	"fmt"

	"veylo/internal/agent/core"
)

const (
	PruneKeepTokens = 40_000
	// PruneMinTokens never blanks a result smaller than this. The placeholder
	// costs about a dozen tokens, so blanking a short result would grow the
	// context and churn the prompt cache for nothing.
	PruneMinTokens       = 50
	PruneMaxSuffixTokens = 8_000
)

type PruneOptions struct {
	KeepTokens      int
	MinTokens       int
	MaxSuffixTokens int
	ProtectPaths    []string
}

type PruneResult struct {
	Messages    []core.Message
	Blanked     int
	Superseded  int
	Useless     int
	SavedTokens int
}

// Prune blanks old tool evidence in place instead of summarizing it. Three
// kinds qualify: a read another read superseded (correctness: the newer content
// is already in context), a result the tool itself marked useless, and any
// result outside the recent window. Errors never qualify, and neither does
// anything a protected tool produced. The stored transcript is untouched; only
// what the model is about to resend changes.
func Prune(messages []core.Message, opts PruneOptions) PruneResult {
	out := PruneResult{Messages: messages}
	if opts.KeepTokens <= 0 {
		opts.KeepTokens = PruneKeepTokens
	}
	if opts.MinTokens <= 0 {
		opts.MinTokens = PruneMinTokens
	}
	if opts.MaxSuffixTokens < 0 {
		opts.MaxSuffixTokens = 0
	}
	if len(messages) == 0 {
		return out
	}

	calls := indexCalls(messages)
	sizes := make([]int, len(messages))
	suffix := make([]int, len(messages)+1)
	for i := len(messages) - 1; i >= 0; i-- {
		sizes[i] = Estimate(messages[i : i+1])
		suffix[i] = suffix[i+1] + sizes[i]
	}
	protectedFrom := 0
	for acc, i := 0, len(messages)-1; i >= 0; i-- {
		acc += sizes[i]
		protectedFrom = i
		if acc >= opts.KeepTokens {
			break
		}
	}
	protected := protectedSet(opts.ProtectPaths)

	lastRead := map[string]int{}
	for mi, m := range messages {
		for _, part := range m.Parts {
			if part.Kind != core.PartToolResult || part.Result == nil || part.Result.IsError {
				continue
			}
			info := calls[part.Result.CallID]
			if info.name == "read" && info.path != "" {
				lastRead[info.path] = mi
			}
		}
	}

	blanked := make(map[[2]int]string)
	for mi, m := range messages {
		for pi, part := range m.Parts {
			if part.Kind != core.PartToolResult || part.Result == nil {
				continue
			}
			result := part.Result
			if result.IsError {
				continue
			}
			info := calls[result.CallID]
			if info.name == "skill" || (info.name == "read" && (protected[info.path] || isSkillPath(info.path))) {
				continue
			}
			pos := [2]int{mi, pi}
			switch {
			case info.name == "read" && info.path != "" && lastRead[info.path] > mi:
				blanked[pos] = supersededNotice
				out.Superseded++
				continue
			case result.Useless:
				if estimateText(resultText(result)) <= estimateText(uselessNotice) {
					continue
				}
				blanked[pos] = uselessNotice
				out.Useless++
				continue
			}
			if mi >= protectedFrom {
				continue
			}
			if opts.MaxSuffixTokens > 0 && suffix[mi+1] > opts.MaxSuffixTokens {
				continue
			}
			text := resultText(result)
			if estimateText(text) < opts.MinTokens {
				continue
			}
			blanked[pos] = omittedNotice(info.name, text, len(result.Content))
			out.Blanked++
		}
	}
	if len(blanked) == 0 {
		return out
	}

	out.Messages = make([]core.Message, len(messages))
	copy(out.Messages, messages)
	for key, notice := range blanked {
		mi, pi := key[0], key[1]
		before := estimateResult(messages[mi].Parts[pi].Result)
		parts := append([]core.Part(nil), out.Messages[mi].Parts...)
		cp := *parts[pi].Result
		cp.Content = []core.Part{{Kind: core.PartText, Text: notice}}
		parts[pi] = core.Part{Kind: core.PartToolResult, Result: &cp}
		out.Messages[mi] = cloneWithParts(out.Messages[mi], parts)
		if saved := before - estimateText(notice); saved > 0 {
			out.SavedTokens += saved
		}
	}
	out.Blanked += out.Superseded + out.Useless
	return out
}

const (
	supersededNotice = "[read superseded by a later read of the same file]"
	uselessNotice    = "[Uneventful result elided]"
)

func omittedNotice(name, text string, parts int) string {
	if name == "" {
		name = "tool"
	}
	return fmt.Sprintf("[old tool output omitted: %s (%d bytes, %d parts)]", name, len(text), parts)
}

type callInfo struct {
	name string
	path string
}

func indexCalls(messages []core.Message) map[core.CallID]callInfo {
	out := map[core.CallID]callInfo{}
	for _, m := range messages {
		for _, part := range m.Parts {
			if part.Kind != core.PartToolCall || part.Call == nil {
				continue
			}
			out[part.Call.ID] = callInfo{name: part.Call.Name, path: argPath(part.Call.Args)}
		}
	}
	return out
}

func argPath(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var args struct {
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal(raw, &args) != nil {
		return ""
	}
	return args.FilePath
}

func isSkillPath(path string) bool {
	return len(path) >= len("skill://") && path[:len("skill://")] == "skill://"
}

func protectedSet(paths []string) map[string]bool {
	if len(paths) == 0 {
		return nil
	}
	out := make(map[string]bool, len(paths))
	for _, p := range paths {
		if p != "" {
			out[p] = true
		}
	}
	return out
}

func estimateText(text string) int {
	return Estimate([]core.Message{{Role: core.RoleTool, Parts: []core.Part{{Kind: core.PartText, Text: text}}}})
}

func estimateResult(result *core.ToolResult) int {
	if result == nil {
		return 0
	}
	return estimateText(resultText(result))
}

func resultText(result *core.ToolResult) string {
	if result == nil {
		return ""
	}
	var b []byte
	for _, part := range result.Content {
		b = append(b, part.Text...)
	}
	return string(b)
}
