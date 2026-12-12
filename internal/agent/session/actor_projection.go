package session

import (
	"encoding/json"
	"fmt"
	"strings"

	"veylo/internal/agent/core"
)

// ProjectionVersion changes when the reduce logic changes; snapshots from
// another version are discarded and the log is replayed instead.
const ProjectionVersion = 6

// Projection is the observable state of a session, rebuilt from the log by a
// pure reducer. It is immutable once returned.
type Projection struct {
	// Messages is the full transcript with tool results attached, as the UI
	// shows it.
	Messages []core.Message
	// History is what the model sees: the summary boundary, then messages.
	// HistorySeqs is parallel to it: the event sequence each message came from,
	// used to place a new compaction boundary exactly at the last dropped
	// message.
	History     []core.Message
	HistorySeqs []uint64
	Usage       core.TokenUsage
	Pending     []core.Interaction
	Model       string
	Mode        string
	Running     bool
	// TurnStatus and TurnReason describe the most recently finished turn. They
	// outlive it so reopening a thread still explains a failure, even when a
	// turn ended with nobody watching.
	TurnStatus    string
	TurnReason    string
	TurnCode      string
	CompactedUpto uint64
	Summary       string
	// Compaction carries what the latest boundary kept verbatim, for the next
	// compaction to merge.
	Compaction core.CompactCarry
	// CompactionReplaced and CompactionMode describe the latest boundary.
	CompactionReplaced int
	CompactionMode     string
	// Todos is the task list the model last wrote with the todo tool.
	Todos []core.TodoItem
	// ToolStatus is the terminal status of each tool call, so the timeline can
	// tell "interrupted" from "failed" without guessing from IsError.
	ToolStatus map[core.CallID]string
	// Leaf is the entry the session continues from. Messages and History are the
	// path to it, not the whole log: an abandoned branch stays on disk and stays
	// readable, but it is not what the model or the transcript shows.
	Leaf uint64
}

// projState is the reducer's mutable accumulator.
type projState struct {
	base     []core.Message
	seqs     []uint64
	results  map[core.CallID]*core.ToolResult
	status   map[core.CallID]string
	usage    core.TokenUsage
	pending  map[core.InteractionID]core.Interaction
	order    []core.InteractionID
	model    string
	mode     string
	running  bool
	turn     string
	reason   string
	code     string
	boundary uint64
	summary  string
	carry    core.CompactCarry
	replaced int
	compact  string
	todos    []core.TodoItem
	// leaf is the entry the next append continues from.
	leaf uint64
	// lastSeq is the newest entry the reducer saw, for snapshot bookkeeping.
	lastSeq uint64
}

func newProjState() *projState {
	return &projState{
		results: map[core.CallID]*core.ToolResult{},
		status:  map[core.CallID]string{},
		pending: map[core.InteractionID]core.Interaction{},
	}
}

func (p *projState) reduce(e core.SessionEvent) {
	if e.Seq > p.lastSeq {
		p.lastSeq = e.Seq
	}
	// Every entry continues the path it was appended on; a branch move points
	// the leaf somewhere else without touching history. The leaf only moves
	// forward here because parallel tool calls can apply out of sequence.
	switch e.Type {
	case core.TypeBranchMoved:
		var data core.BranchMovedData
		if json.Unmarshal(e.Payload, &data) == nil && data.To > 0 {
			p.leaf = data.To
		}
		return
	}
	if e.Seq > p.leaf {
		p.leaf = e.Seq
	}
	switch e.Type {
	case core.TypeSessionModel:
		var data core.ModelSetData
		if json.Unmarshal(e.Payload, &data) == nil {
			p.model = data.Model
		}
	case core.TypeSessionMode:
		var data core.ModeSetData
		if json.Unmarshal(e.Payload, &data) == nil {
			p.mode = data.Mode
		}
	case core.TypeTurnStarted:
		p.running = true
		// A new turn supersedes the previous outcome; keeping the old reason
		// would make a stale banner sit above a running answer.
		p.turn, p.reason, p.code = "", "", ""
	case core.TypeTurnEnded:
		p.running = false
		var data core.TurnEndedData
		if json.Unmarshal(e.Payload, &data) == nil {
			p.usage = p.usage.Add(data.Usage)
			p.turn, p.reason, p.code = data.Status, data.Reason, data.Code
		}
	case core.TypeMessageUser, core.TypeMessageAssistant, core.TypeMessageReminder:
		var data core.MessageData
		if json.Unmarshal(e.Payload, &data) == nil && len(data.Message.Parts) > 0 {
			// Keep the request's reported usage on the message: it is the anchor
			// for the next context estimate, and it must survive a snapshot.
			data.Message.Trace = data.Trace
			p.base = append(p.base, data.Message)
			p.seqs = append(p.seqs, e.Seq)
			if e.Type == core.TypeMessageAssistant {
				p.readTodos(data.Message)
			}
		}
	case core.TypeToolFinished:
		var data core.ToolFinishedData
		if json.Unmarshal(e.Payload, &data) == nil {
			if data.Result != nil {
				res := &core.ToolResult{
					CallID:  data.Call,
					Content: data.Result.Message.Parts,
					IsError: data.Status == "error",
					Display: data.Display,
					Note:    data.Note,
					Tainted: data.Tainted,
					Useless: data.Useless && data.Status != "error",
				}
				p.results[data.Call] = res
			}
			p.status[data.Call] = data.Status
		}
	case core.TypeSubagentReport:
		var data core.SubagentReportData
		if json.Unmarshal(e.Payload, &data) == nil && strings.TrimSpace(data.Report) != "" {
			status := data.Status
			if status == "" {
				status = "finished"
			}
			agent := data.Agent
			if agent == "" {
				agent = "subagent"
			}
			text := fmt.Sprintf("Background agent %q finished (%s):\n%s", agent, status, strings.TrimSpace(data.Report))
			if strings.TrimSpace(data.Footer) != "" {
				text += "\n" + strings.TrimSpace(data.Footer)
			}
			// The report is evidence, not something the user said: a system
			// message marked tainted is framed at prompt assembly.
			msg := core.Message{
				ID: string(data.Child), Role: core.RoleSystem, Tainted: true,
				Parts: []core.Part{{Kind: core.PartText, Text: text}},
			}
			p.base = append(p.base, msg)
			p.seqs = append(p.seqs, e.Seq)
		}
	case core.TypeInteractionRequested:
		var data core.InteractionRequestedData
		if json.Unmarshal(e.Payload, &data) == nil {
			if _, ok := p.pending[data.Interaction.ID]; !ok {
				p.order = append(p.order, data.Interaction.ID)
			}
			p.pending[data.Interaction.ID] = data.Interaction
		}
	case core.TypeInteractionResolved:
		var data core.InteractionResolvedData
		if json.Unmarshal(e.Payload, &data) == nil {
			if data.By == "expired" {
				if in, ok := p.pending[data.ID]; ok &&
					(in.Kind == core.InteractionQuestion || in.Kind == core.InteractionPlanReview) {
					in.Expired = true
					p.pending[data.ID] = in
					break
				}
			}
			delete(p.pending, data.ID)
			for i, id := range p.order {
				if id == data.ID {
					p.order = append(p.order[:i], p.order[i+1:]...)
					break
				}
			}
		}
	case core.TypeBranchSummary:
		var data core.BranchSummaryData
		if json.Unmarshal(e.Payload, &data) == nil && strings.TrimSpace(data.Summary) != "" {
			// The summary sits where the new branch continues, so both the model
			// and the timeline see what the abandoned branch did.
			p.base = append(p.base, core.BranchSummaryMessage(data.Summary))
			p.seqs = append(p.seqs, e.Seq)
		}
	case core.TypeCompactBoundary:
		var data core.CompactBoundaryData
		if json.Unmarshal(e.Payload, &data) == nil {
			p.boundary = data.UptoSeq
			p.summary = data.Summary
			p.carry = data.Carry
			p.replaced = data.ReplacedTokens
			p.compact = data.Mode
		}
	}
}

// readTodos replaces the task list from the newest todo tool call. The todo
// tool writes the complete list every time, so no merge is needed.
func (p *projState) readTodos(m core.Message) {
	for _, part := range m.Parts {
		if part.Kind != core.PartToolCall || part.Call == nil || part.Call.Name != "todo" {
			continue
		}
		var args struct {
			Todos []core.TodoItem `json:"todos"`
		}
		if json.Unmarshal(part.Call.Args, &args) == nil {
			p.todos = args.Todos
		}
	}
}

func (p *projState) snapshot() Projection {
	msgs := make([]core.Message, len(p.base))
	copy(msgs, p.base)
	// Attach tool results to the assistant messages that called them.
	for i := range msgs {
		var parts []core.Part
		for _, part := range msgs[i].Parts {
			parts = append(parts, part)
			if part.Kind == core.PartToolCall && part.Call != nil {
				if res, ok := p.results[part.Call.ID]; ok {
					parts = append(parts, core.Part{Kind: core.PartToolResult, Result: res})
				}
			}
		}
		msgs[i].Parts = parts
	}

	history := make([]core.Message, 0, len(msgs)+1)
	historySeqs := make([]uint64, 0, len(msgs)+1)
	if p.boundary > 0 && p.summary != "" {
		history = append(history, core.CompactionMessage(p.summary, p.carry))
		historySeqs = append(historySeqs, p.boundary)
	}
	for i, m := range msgs {
		if p.seqs[i] <= p.boundary {
			continue
		}
		history = append(history, m)
		historySeqs = append(historySeqs, p.seqs[i])
	}

	pending := make([]core.Interaction, 0, len(p.order))
	for _, id := range p.order {
		if it, ok := p.pending[id]; ok {
			pending = append(pending, it)
		}
	}
	statuses := make(map[core.CallID]string, len(p.status))
	for id, s := range p.status {
		statuses[id] = s
	}
	return Projection{
		Messages: msgs, History: history, HistorySeqs: historySeqs,
		Usage: p.usage, Pending: pending,
		Model: p.model, Mode: p.mode, Running: p.running,
		TurnStatus: p.turn, TurnReason: p.reason, TurnCode: p.code,
		CompactedUpto: p.boundary, Summary: p.summary,
		Compaction: p.carry, CompactionReplaced: p.replaced, CompactionMode: p.compact,
		Todos:      append([]core.TodoItem(nil), p.todos...),
		ToolStatus: statuses,
		Leaf:       p.leaf,
	}
}
