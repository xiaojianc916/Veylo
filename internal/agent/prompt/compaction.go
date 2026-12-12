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

// CompactMode says how a summary is requested.
type CompactMode uint8

const (
	// CompactCached resends the session's own system prompt, tools and history
	// with the instruction appended, so the provider's cached prefix is reused.
	CompactCached CompactMode = iota
	// CompactCondensed sends a clipped plain-text transcript instead, for a
	// history too large to resend.
	CompactCondensed
)

func (m CompactMode) String() string {
	if m == CompactCondensed {
		return "condensed"
	}
	return "cached"
}

// CompactRequest is what a summarizer receives. The message list is already
// built: cached mode carries the session's real context, condensed mode a
// transcript that fits the window.
type CompactRequest struct {
	Mode     CompactMode
	System   string
	Tools    []ToolDef
	Messages []core.Message
	// Transcript is the condensed body, for diagnostics and tests.
	Transcript  string
	PrevSummary string
	Focus       string
	Budget      int
}

// SummarizeFunc turns a CompactRequest into a summary. It also reports the
// request's usage: a compaction is a real model call, and the ledger records it
// separately from the turn it belongs to. The loop supplies it; a nil function
// disables summary compaction.
type SummarizeFunc func(ctx context.Context, req CompactRequest) (text string, usage core.TokenUsage, err error)

// CompactOptions are the inputs a compaction needs beyond the messages.
type CompactOptions struct {
	// KeepTokens is how much recent context stays verbatim; 0 uses the default.
	KeepTokens int
	// Seqs is parallel to the messages: the event sequence each came from. The
	// boundary is placed at the last dropped message, so the kept messages stay
	// in the model's context.
	Seqs        []uint64
	Prev        core.CompactCarry
	PrevSummary string
	System      string
	Tools       []ToolDef
	Focus       string
	// ForceCondensed starts with a condensed transcript (after an overflow).
	ForceCondensed bool
	// Window and Reserve size the summary request; 0 means "unknown".
	Window  int
	Reserve int
	// Cap bounds a condensed transcript in tokens (after a rejected request).
	Cap int
	// Root makes carried file paths workspace-relative when they are inside it.
	Root string
}

// Summary is the outcome of a successful compaction.
type Summary struct {
	Text string
	// Messages is the compacted history: the summary block and the kept
	// messages. The loop re-reads the projection instead, but tests and other
	// callers use it.
	Messages []core.Message
	// UptoSeq is the sequence of the last summarized message.
	UptoSeq uint64
	Carry   core.CompactCarry
	Mode    CompactMode
	// ReplacedTokens is the estimated input the summary replaced.
	ReplacedTokens int
	// Usage is what the summarizer request cost. A failed compaction reports the
	// usage of the attempt that got furthest.
	Usage core.TokenUsage
}

const (
	// DefaultKeepTokens is the recent context a compaction keeps verbatim.
	DefaultKeepTokens = 20_000
	// MaxUserMessages and UserMessageBytes bound the verbatim user carry.
	MaxUserMessages  = 8
	UserMessageBytes = 4000
	// MaxFiles bounds the carried read and modified file lists.
	MaxFiles = 60
	// condensedTranscriptShare is the fraction of the compaction limit a
	// condensed transcript may use; the instruction and the summary need the
	// rest.
	condensedTranscriptShare = 6
	condensedTranscriptMax   = 120_000
)

// Compact summarizes the oldest messages so the next request fits. It chooses
// a token budget rather than a message count, always keeps the newest model
// turn, carries the user's messages and the touched files forward, and falls
// back to a condensed transcript when the history itself no longer fits a
// request.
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
		// Everything fits: there is nothing to summarize.
		return Summary{}, nil
	}
	cut := chooseCut(messages, keep)
	// A budget smaller than the newest message would drop everything; keep at
	// least that message so the model still sees where the work stands.
	if cut >= len(messages) {
		cut = len(messages) - 1
	}
	// The newest model turn is always kept: it is the step the work continues
	// from, and summarizing it would loop the model back onto itself.
	if last := lastAssistant(messages); last >= 0 && cut > last {
		cut = last
	}
	// A cut inside a tool exchange would leave a call on one side and its result
	// on the other; Repair then deletes the orphan, so evidence neither the
	// summary nor the kept suffix saw disappears.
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
		// The cached request would resend a history that does not fit; there is
		// no point in trying it.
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
	// A failed attempt still cost tokens; the ledger records it.
	return Summary{Usage: lastUsage}, lastErr
}

// chooseCut returns the index of the first message kept verbatim: walking back
// from the newest message, it stops once the kept suffix fills the budget.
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

// normalizeCut moves a cut point off a tool exchange. Splitting a call from its
// result is never acceptable: the summarized request would carry a call with no
// answer, and the kept suffix would start with a result whose call it cannot
// see, which Repair deletes. Moving back keeps the whole exchange in the kept
// suffix; if there is nothing before it to summarize, moving forward keeps the
// whole exchange in the summarized prefix instead.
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

// isToolResultMessage reports a message that carries tool output without the
// call that produced it: a dedicated result message, or a result part standing
// alone. A message that carries its own call and result is a complete unit, so
// a cut before it is safe.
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

// CompactInstruction is the instruction appended to a cached request. It tells
// the model not to call tools and what the summary must contain.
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

// Transcript renders a bounded plain-text transcript for a history too large to
// resend. Long messages and tool output are cut, reasoning is left out, and
// the oldest entries are dropped when the whole would exceed budget; the
// previous summary is always kept.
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

// transcriptEntry renders one message for a condensed transcript. Tool results
// are attached to the assistant message that called them, so they are rendered
// right after their call in the same entry.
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

// CollectCarry merges the previous carry with what messages[:cut] touched.
// Paths are made workspace-relative when they are inside root; the two file
// lists are deduplicated and bounded.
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
	// A file that was changed is listed as changed only.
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

// toolPath extracts the file a read/write/edit/apply_patch call touched.
func toolPath(call *core.ToolCall) (string, string) {
	switch call.Name {
	case "read", "write", "edit", "apply_patch":
	default:
		return "", ""
	}
	var args struct {
		FilePath string `json:"file_path"`
		Path     string `json:"path"`
		Patch    string `json:"patch"`
	}
	_ = json.Unmarshal(call.Args, &args)
	path := args.FilePath
	if path == "" {
		path = args.Path
	}
	kind := "read"
	if call.Name != "read" {
		kind = "write"
	}
	if call.Name == "apply_patch" {
		for _, line := range strings.Split(args.Patch, "\n") {
			for _, prefix := range []string{"*** Add File: ", "*** Update File: ", "*** Delete File: ", "*** Move to: "} {
				if strings.HasPrefix(line, prefix) {
					return strings.TrimSpace(strings.TrimPrefix(line, prefix)), kind
				}
			}
		}
		return "", ""
	}
	return path, kind
}

func carryPath(path, root string) string {
	path = strings.TrimSpace(path)
	if path == "" || root == "" {
		return path
	}
	// filepath.Rel understands both native absolute paths and the POSIX-style
	// paths a model may emit on Windows; a result that climbs out of the root
	// means the path is not inside it, so it stays as written.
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
