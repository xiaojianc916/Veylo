package session

import (
	"encoding/json"

	"veylo/internal/agent/core"
)

// projSnapshot is the exported, versioned form of the reducer state for the
// snapshot store; the live reducer uses maps and unexported fields.
type projSnapshot struct {
	Base       []core.Message             `json:"base"`
	Seqs       []uint64                   `json:"seqs"`
	Results    map[core.CallID]toolResult `json:"results"`
	Status     map[core.CallID]string     `json:"status"`
	Usage      core.TokenUsage            `json:"usage"`
	Pending    []core.Interaction         `json:"pending"`
	Model      string                     `json:"model"`
	Mode       string                     `json:"mode"`
	Running    bool                       `json:"running"`
	TurnStatus string                     `json:"turn_status,omitempty"`
	TurnReason string                     `json:"turn_reason,omitempty"`
	Boundary   uint64                     `json:"boundary"`
	Summary    string                     `json:"summary"`
	Carry      core.CompactCarry          `json:"carry,omitempty"`
	Replaced   int                        `json:"replaced,omitempty"`
	Compact    string                     `json:"compact,omitempty"`
	Todos      []core.TodoItem            `json:"todos,omitempty"`
	Leaf       uint64                     `json:"leaf,omitempty"`
}

type toolResult struct {
	CallID  core.CallID `json:"call"`
	Content []core.Part `json:"content"`
	IsError bool        `json:"is_error"`
	// Display carries the tool's rich card, which for Read includes the hash
	// and stat a resumed edit needs. Without it a restart silently loses
	// read-before-edit credentials.
	Display json.RawMessage `json:"display,omitempty"`
	// Note is harness guidance kept beside the result, not inside it.
	Note string `json:"note,omitempty"`
	// Tainted marks output that is evidence, not instructions.
	Tainted bool `json:"tainted,omitempty"`
	// Useless marks a successful result that taught nothing, which pruning may
	// elide before the recent window ends.
	Useless bool `json:"useless,omitempty"`
}

func exportProjection(p *projState) json.RawMessage {
	s := projSnapshot{
		Base: p.base, Seqs: p.seqs, Status: p.status, Usage: p.usage,
		Model: p.model, Mode: p.mode, Running: p.running,
		TurnStatus: p.turn, TurnReason: p.reason,
		Boundary: p.boundary, Summary: p.summary,
		Carry: p.carry, Replaced: p.replaced, Compact: p.compact,
		Todos:   p.todos,
		Leaf:    p.leaf,
		Results: map[core.CallID]toolResult{},
	}
	for k, v := range p.results {
		s.Results[k] = toolResult{
			CallID: v.CallID, Content: v.Content, IsError: v.IsError,
			Display: v.Display, Note: v.Note, Tainted: v.Tainted, Useless: v.Useless,
		}
	}
	for _, id := range p.order {
		if it, ok := p.pending[id]; ok {
			s.Pending = append(s.Pending, it)
		}
	}
	data, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	return data
}

// importProjection restores a reducer state, or reports false for a snapshot
// that does not decode.
func importProjection(data json.RawMessage) (*projState, bool) {
	if len(data) == 0 {
		return nil, false
	}
	var s projSnapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, false
	}
	p := newProjState()
	p.base = s.Base
	p.seqs = s.Seqs
	p.usage = s.Usage
	p.model = s.Model
	p.mode = s.Mode
	p.running = s.Running
	p.turn = s.TurnStatus
	p.reason = s.TurnReason
	p.boundary = s.Boundary
	p.summary = s.Summary
	p.carry = s.Carry
	p.replaced = s.Replaced
	p.compact = s.Compact
	p.todos = s.Todos
	p.leaf = s.Leaf
	for k, v := range s.Status {
		p.status[k] = v
	}
	for k, v := range s.Results {
		res := &core.ToolResult{
			CallID: v.CallID, Content: v.Content, IsError: v.IsError, Display: v.Display,
			Note: v.Note, Tainted: v.Tainted, Useless: v.Useless,
		}
		p.results[k] = res
	}
	for _, it := range s.Pending {
		p.pending[it.ID] = it
		p.order = append(p.order, it.ID)
	}
	return p, true
}
