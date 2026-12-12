package prompt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"veylo/internal/agent/core"
)

type CompactMode uint8

const (
	CompactCached CompactMode = iota
	CompactCondensed
)

func (m CompactMode) String() string {
	if m == CompactCondensed {
		return "condensed"
	}
	return "cached"
}

type CompactRequest struct {
	Mode        CompactMode
	System      string
	Tools       []ToolDef
	Messages    []core.Message
	Transcript  string
	PrevSummary string
	Focus       string
	Budget      int
}

type SummarizeFunc func(ctx context.Context, req CompactRequest) (text string, usage core.TokenUsage, err error)

type CompactOptions struct {
	KeepTokens     int
	Seqs           []uint64
	Prev           core.CompactCarry
	PrevSummary    string
	System         string
	Tools          []ToolDef
	Focus          string
	ForceCondensed bool
	Window         int
	Reserve        int
	Cap            int
	Root           string
}

type Summary struct {
	Text           string
	Messages       []core.Message
	UptoSeq        uint64
	Carry          core.CompactCarry
	Mode           CompactMode
	ReplacedTokens int
	Usage          core.TokenUsage
}

const (
	DefaultKeepTokens        = 20_000
	MaxUserMessages          = 8
	UserMessageBytes         = 4000
	MaxFiles                 = 60
	condensedTranscriptShare = 6
	condensedTranscriptMax   = 120_000
)

func Compact(ctx context.Context, messages []core.Message, opts CompactOptions, summarize SummarizeFunc) (Summary, error) {
	if summarize == nil {
		return Summary{}, errors.New("no summarizer is configured")
	}
	if len(messages) == 0 {
		return Summary{}, nil
	}
	if len(opts.Seqs) != len(messages) {
		return Summary{}, fmt.Errorf("compaction needs one sequence per message (%d messages, %d sequences)", len(messages), len(opts.Seqs))
	}
	keep := opts.KeepTokens
	if keep <= 0 {
		keep = DefaultKeepTokens
	}
	total := Estimate(messages)
	if total <= keep {
		return Summary{}, nil
	}
	cut := chooseCut(messages, keep)
	if cut >= len(messages) {
		cut = len(messages) - 1
	}
	if last := lastAssistant(messages); last >= 0 && cut > last {
		cut = last
	}
	cut = normalizeCut(messages, cut)
	if cut <= 0 || cut >= len(messages) {
		return Summary{}, nil
	}
	carry := CollectCarry(opts.Prev, messages[:cut], opts.Root)
	replaced := Estimate(messages[:cut])

	modes := []CompactMode{CompactCached, CompactCondensed}
	if opts.ForceCondensed {
		modes = []CompactMode{CompactCondensed}
	} else if opts.Window > 0 && total+2000 > opts.Window {
		modes = []CompactMode{CompactCondensed}
	}
	var lastErr error
	var lastUsage core.TokenUsage
	for _, mode := range modes {
		req := buildCompactRequest(mode, messages, cut, opts, carry)
		text, usage, err := summarize(ctx, req)
		lastUsage = usage
		if err != nil {
			lastErr = err
			continue
		}
		text = CleanSummary(text)
		if strings.TrimSpace(text) == "" {
			lastErr = errors.New("the summarizer returned an empty summary")
			continue
		}
		return Summary{
			Text: text, Messages: append([]core.Message{core.CompactionMessage(text, carry)}, Repair(messages[cut:])...),
			UptoSeq: opts.Seqs[cut-1], Carry: carry, Mode: mode, ReplacedTokens: replaced,
			Usage: usage,
		}, nil
	}
	if lastErr == nil {
		lastErr = errors.New("compaction failed")
	}
	return Summary{Usage: lastUsage}, lastErr
}

func chooseCut(messages []core.Message, keep int) int {
	acc := 0
	one := make([]core.Message, 1)
	for i := len(messages) - 1; i >= 0; i-- {
		one[0] = messages[i]
		acc += Estimate(one)
		if acc > keep {
			return i + 1
		}
	}
	return len(messages)
}

func lastAssistant(messages []core.Message) int {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == core.RoleAssistant {
			return i
		}
	}
	return -1
}

// A cut never separates a call from its result: the summarized request would
// carry a call with no answer, and the kept suffix would start with a result
// whose call Repair deletes. Moving back keeps the whole exchange in the kept
// suffix; with nothing before it to summarize, moving forward keeps it in the
// summarized prefix instead.
func normalizeCut(messages []core.Message, cut int) int {
	if cut <= 0 || cut >= len(messages) {
		return cut
	}
	startsAtResult := cut
	for cut > 0 && isToolResultMessage(messages[cut]) {
		cut--
	}
	if cut > 0 {
		return cut
	}
	for cut = startsAtResult; cut < len(messages) && isToolResultMessage(messages[cut]); cut++ {
	}
	return cut
}

func isToolResultMessage(m core.Message) bool {
	if m.Role == core.RoleTool {
		return true
	}
	hasResult, hasCall := false, false
	for _, part := range m.Parts {
		switch part.Kind {
		case core.PartToolResult:
			hasResult = true
		case core.PartToolCall:
			hasCall = true
		}
	}
	return hasResult && !hasCall
}

func buildCompactRequest(mode CompactMode, messages []core.Message, cut int, opts CompactOptions, carry core.CompactCarry) CompactRequest {
	instr := CompactInstruction(opts.Focus)
	req := CompactRequest{
		Mode: mode, PrevSummary: opts.PrevSummary, Focus: opts.Focus,
	}
	switch mode {
	case CompactCached:
		req.System = opts.System
		req.Tools = opts.Tools
		msgs := make([]core.Message, 0, len(messages)+1)
		msgs = append(msgs, messages...)
		msgs = append(msgs, core.Message{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: instr}}})
		req.Messages = msgs
	case CompactCondensed:
		req.System = CompactSystemPrompt()
		budget := condensedBudget(opts)
		req.Budget = budget
		filtered := make([]core.Message, 0, len(messages))
		for _, m := range messages {
			if m.Role == core.RoleSystem && isSummaryMessage(m) {
				continue
			}
			filtered = append(filtered, m)
		}
		transcript := Transcript(opts.PrevSummary, filtered, budget)
		req.Transcript = transcript
		body := "<transcript>\n" + transcript + "\n</transcript>\n\n" + instr
		req.Messages = []core.Message{{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: body}}}}
	}
	return req
}

func condensedBudget(opts CompactOptions) int {
	budget := condensedTranscriptMax
	if opts.Window > 0 {
		limit := CompactionLimit(opts.Window, opts.Reserve, SummaryThreshold)
		if share := limit * condensedTranscriptShare / 10; share < budget {
			budget = share
		}
	}
	if opts.Cap > 0 && opts.Cap < budget {
		budget = opts.Cap
	}
	if budget < 2000 {
		budget = 2000
	}
	return budget
}

func CompactInstruction(focus string) string {
	var b strings.Builder
	b.WriteString("Do not call any tools for this request. Summarize this conversation so far: your summary replaces it, and the work continues from the summary alone plus the most recent messages, which are kept verbatim after it. If the conversation begins with an earlier summary, carry forward everything in it that still matters; it is discarded.\n\n")
	b.WriteString("Use these sections, leaving out any that would be empty:\n")
	b.WriteString("## Goal: what the user wants, in their terms, including changes of direction.\n")
	b.WriteString("## Constraints and preferences: instructions, rules and preferences the user stated that still apply (quote them).\n")
	b.WriteString("## Progress: Done, In progress, Blocked.\n")
	b.WriteString("## Key decisions: what was decided and why.\n")
	b.WriteString("## Files: files created, changed or central to the task, and what changed or why they matter.\n")
	b.WriteString("## Commands and results: builds, tests and other commands that matter, with their outcome (exact error text for failures still open).\n")
	b.WriteString("## Next steps: the concrete next actions.\n")
	b.WriteString("## Critical context: anything else needed to continue (identifiers, values, URLs, partial findings).\n\n")
	b.WriteString("Be specific and dense: exact paths, names, numbers and error messages; no pleasantries.\n")
	if focus = strings.TrimSpace(focus); focus != "" {
		fmt.Fprintf(&b, "\nThe user asked the summary to focus on: %s", focus)
	}
	return b.String()
}

func Transcript(prevSummary string, messages []core.Message, budget int) string {
	prev := clipText(strings.TrimSpace(prevSummary), 40_000)
	room := budget - Estimate([]core.Message{{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: prev}}}}) - 64
	var kept []string
	omitted := 0
	for i := len(messages) - 1; i >= 0; i-- {
		entry := transcriptEntry(messages[i])
		if entry == "" {
			continue
		}
		n := Estimate([]core.Message{{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: entry}}}})
		if n > room {
			omitted = i + 1
			break
		}
		room -= n
		kept = append(kept, entry)
	}
	var b strings.Builder
	if prev != "" {
		fmt.Fprintf(&b, "<earlier-summary>\n%s\n</earlier-summary>\n\n", prev)
	}
	if omitted > 0 {
		fmt.Fprintf(&b, "[… %d earlier entries omitted to fit …]\n\n", omitted)
	}
	for i := len(kept) - 1; i >= 0; i-- {
		b.WriteString(kept[i])
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

func transcriptEntry(m core.Message) string {
	if m.Role == core.RoleSystem && isSummaryMessage(m) {
		return ""
	}
	names := make(map[core.CallID]string)
	for _, p := range m.Parts {
		if p.Kind == core.PartToolCall && p.Call != nil {
			names[p.Call.ID] = p.Call.Name
		}
	}
	var b strings.Builder
	switch m.Role {
	case core.RoleUser:
		text := clipText(textOf(m), 6000)
		if strings.TrimSpace(text) == "" {
			return ""
		}
		fmt.Fprintf(&b, "[user]\n%s", text)
	case core.RoleSystem:
		text := clipText(textOf(m), 2000)
		if strings.TrimSpace(text) == "" {
			return ""
		}
		fmt.Fprintf(&b, "[context]\n%s", text)
	case core.RoleAssistant:
		for _, p := range m.Parts {
			switch p.Kind {
			case core.PartText:
				if text := clipText(strings.TrimSpace(p.Text), 4000); text != "" {
					fmt.Fprintf(&b, "[assistant]\n%s\n", text)
				}
			case core.PartToolCall:
				if p.Call != nil {
					fmt.Fprintf(&b, "[tool call %s] %s\n", p.Call.Name, clipText(string(p.Call.Args), 600))
				}
			case core.PartToolResult:
				if p.Result == nil {
					continue
				}
				name := names[p.Result.CallID]
				if name == "" {
					name = "tool"
				}
				status := ""
				if p.Result.IsError {
					status = ", error"
				}
				fmt.Fprintf(&b, "[tool result %s%s]\n%s\n", name, status, clipText(partsText(p.Result.Content), 1500))
			}
		}
	default:
		return ""
	}
	return strings.TrimSpace(b.String())
}

func CollectCarry(prev core.CompactCarry, messages []core.Message, root string) core.CompactCarry {
	var users, read, modified []string
	touch := func(list *[]string, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		for i, existing := range *list {
			if existing == value {
				*list = append((*list)[:i], (*list)[i+1:]...)
				break
			}
		}
		*list = append(*list, value)
	}
	for _, m := range messages {
		if m.Role == core.RoleUser {
			if text := clipText(textOf(m), UserMessageBytes); strings.TrimSpace(text) != "" {
				touch(&users, text)
			}
			continue
		}
		for _, p := range m.Parts {
			if p.Kind == core.PartToolCall && p.Call != nil {
				path, kind := toolPath(p.Call)
				if path == "" {
					continue
				}
				path = carryPath(path, root)
				switch kind {
				case "read":
					touch(&read, path)
				case "write", "edit":
					touch(&modified, path)
				}
			}
			if p.Kind == core.PartToolResult && p.Result != nil && len(p.Result.Display) > 0 {
				var d struct {
					Kind string `json:"kind"`
					Path string `json:"path"`
				}
				if json.Unmarshal(p.Result.Display, &d) == nil && d.Path != "" {
					path := carryPath(d.Path, root)
					switch d.Kind {
					case "read":
						touch(&read, path)
					case "write", "edit":
						touch(&modified, path)
					}
				}
			}
		}
	}
	filteredRead := read[:0]
	for _, path := range read {
		changed := false
		for _, m := range modified {
			if m == path {
				changed = true
				break
			}
		}
		if !changed {
			filteredRead = append(filteredRead, path)
		}
	}
	next := core.CompactCarry{UserMessages: users, FilesRead: filteredRead, FilesModified: modified}
	return prev.MergeOrdered(next, MaxUserMessages, MaxFiles)
}

func toolPath(call *core.ToolCall) (string, string) {
	switch call.Name {
	case "read", "write", "edit", "apply_patch":
	default:
		return "", ""
	}
	kind := "read"
	if call.Name != "read" {
		kind = "write"
	}
	if call.Name == "apply_patch" {
		var args struct {
			PatchText string `json:"patch_text"`
		}
		_ = json.Unmarshal(call.Args, &args)
		for _, line := range strings.Split(args.PatchText, "\n") {
			for _, prefix := range []string{"*** Add File: ", "*** Update File: ", "*** Delete File: ", "*** Move to: "} {
				if strings.HasPrefix(line, prefix) {
					return strings.TrimSpace(strings.TrimPrefix(line, prefix)), kind
				}
			}
		}
		return "", ""
	}
	var args struct {
		FilePath string `json:"file_path"`
	}
	_ = json.Unmarshal(call.Args, &args)
	return args.FilePath, kind
}

func carryPath(path, root string) string {
	path = strings.TrimSpace(path)
	if path == "" || root == "" {
		return path
	}
	if rel, err := filepath.Rel(root, path); err == nil && rel != "." && !filepath.IsAbs(rel) &&
		rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return rel
	}
	return path
}

func textOf(m core.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Kind == core.PartText {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func partsText(parts []core.Part) string {
	var b strings.Builder
	for _, p := range parts {
		if p.Kind == core.PartText {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func clipText(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + " …"
}
