package session

import (
	"context"
	"encoding/json"
	"fmt"

	"poietica/internal/agent/core"
)

// recover repairs a session whose process died in the middle of a turn.
//
// The rules depend on tool.started being written before execution and the
// database committing synchronously:
//
//   - no tool.started means the call never ran;
//   - tool.started without tool.finished means it may have run.
//
// The repaired history always pairs every tool call with a result, which every
// provider requires, and the repair never retries anything: a call that may
// have had effects is the model's decision to repeat, after checking state.
func (a *Actor) recover(ctx context.Context, _ []core.SessionEvent) error {
	events, err := a.deps.Log.Read(ctx, a.id, 0, 0)
	if err != nil {
		return err
	}
	turn, hasOpen := openTurn(events)
	if !hasOpen {
		return nil
	}
	var repairs []string

	// 1. Keep the streamed draft, text only.
	if a.deps.Drafts != nil {
		draft, ok, err := a.deps.Drafts.Get(ctx, a.id)
		if err == nil && ok && len(draft.Text) > 0 {
			msg := core.Message{
				ID: string(core.NewCallID()), Role: core.RoleAssistant,
				Parts:     []core.Part{{Kind: core.PartText, Text: draft.Text}},
				Truncated: true,
			}
			if err := a.Append(ctx, core.SessionEvent{
				Type: core.TypeMessageAssistant, Turn: turn, Step: draft.Step,
				Payload: must(core.MessageData{Message: msg}),
			}); err != nil {
				return err
			}
			repairs = append(repairs, "kept the partial assistant answer")
			_ = a.deps.Drafts.Clear(ctx, a.id)
		}
	}

	// 2. Settle calls that never finished.
	calls, started, finished := turnCalls(events, turn)
	children := spawnedChildren(events)
	for _, call := range calls {
		if finished[call.id] {
			continue
		}
		executed := core.ExecutedNo
		text := "Not executed: the session ended before this call ran."
		if started[call.id] {
			executed = core.ExecutedUnknown
			text = fmt.Sprintf("Execution was interrupted; the result is unknown and may have had side effects (effects: %s). Check the current state before retrying.", call.effects)
		}
		if child, ok := children[call.callID]; ok && call.name == "task" {
			executed = core.ExecutedUnknown
			if report := childReport(ctx, a.deps.Log, child); report != "" {
				text = "The subagent was interrupted. Partial report:\n" + report
			} else {
				text = "The subagent was interrupted before it produced a report."
			}
		}
		result := core.Message{Role: core.RoleTool, Parts: []core.Part{{Kind: core.PartText, Text: text}}}
		if err := a.Append(ctx, core.SessionEvent{
			Type: core.TypeToolFinished, Turn: turn,
			Payload: must(core.ToolFinishedData{
				Call: call.callID, Name: call.name, Status: "interrupted", Executed: executed,
				Result: &core.MessageData{Message: result},
			}),
		}); err != nil {
			return err
		}
		if executed == core.ExecutedUnknown {
			repairs = append(repairs, "marked "+call.name+" interrupted: it may have run")
		} else {
			repairs = append(repairs, "marked "+call.name+" interrupted: it never ran")
		}
	}

	// 3. Expire pending interactions.
	for _, id := range pendingInteractions(events, turn) {
		if err := a.Append(ctx, core.SessionEvent{
			Type: core.TypeInteractionResolved, Turn: turn,
			Payload: must(core.InteractionResolvedData{ID: id, By: "expired"}),
		}); err != nil {
			return err
		}
		repairs = append(repairs, "expired a pending interaction")
	}

	// 4. End the turn.
	if err := a.Append(ctx, core.SessionEvent{
		Type: core.TypeTurnEnded, Turn: turn,
		Payload: must(core.TurnEndedData{Status: "interrupted", Reason: "the process ended during this turn"}),
	}); err != nil {
		return err
	}
	repairs = append(repairs, "ended the interrupted turn")

	// 5. Record what was repaired.
	if len(repairs) > 0 {
		if err := a.Append(ctx, core.SessionEvent{
			Type: core.TypeRecoveryApplied, Turn: turn,
			Payload: must(core.RecoveryAppliedData{Repairs: repairs}),
		}); err != nil {
			return err
		}
	}
	return nil
}

// spawnedChildren maps a task tool call to the child session it started.
func spawnedChildren(events []core.SessionEvent) map[core.CallID]core.SessionID {
	out := map[core.CallID]core.SessionID{}
	for _, e := range events {
		if e.Type != core.TypeSubagentSpawned {
			continue
		}
		var data core.SubagentSpawnedData
		if json.Unmarshal(e.Payload, &data) == nil && data.Call != "" && data.Child != "" {
			out[data.Call] = data.Child
		}
	}
	return out
}

// childReport returns the newest assistant text in a child session, so a
// parent repair can attach what the subagent managed to say.
func childReport(ctx context.Context, log interface {
	Read(context.Context, core.SessionID, uint64, int) ([]core.SessionEvent, error)
}, child core.SessionID) string {
	events, err := log.Read(ctx, child, 0, 0)
	if err != nil {
		return ""
	}
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Type != core.TypeMessageAssistant {
			continue
		}
		var data core.MessageData
		if json.Unmarshal(events[i].Payload, &data) != nil {
			continue
		}
		var b []byte
		for _, p := range data.Message.Parts {
			if p.Kind == core.PartText {
				b = append(b, p.Text...)
			}
		}
		if len(b) > 0 {
			return string(b)
		}
	}
	return ""
}

// openTurn finds the last turn.started with no turn.ended after it.
func openTurn(events []core.SessionEvent) (core.TurnID, bool) {
	ended := map[core.TurnID]bool{}
	for _, e := range events {
		if e.Type == core.TypeTurnEnded {
			ended[e.Turn] = true
		}
	}
	var last core.TurnID
	found := false
	for _, e := range events {
		if e.Type == core.TypeTurnStarted && !ended[e.Turn] {
			last = e.Turn
			found = true
		}
	}
	return last, found
}

type callInfo struct {
	id      core.CallID
	callID  core.CallID
	name    string
	effects string
}

// turnCalls collects the tool calls a turn made, the calls that started, and
// the calls that finished.
func turnCalls(events []core.SessionEvent, turn core.TurnID) (calls []callInfo, started map[core.CallID]bool, finished map[core.CallID]bool) {
	started = map[core.CallID]bool{}
	finished = map[core.CallID]bool{}
	for _, e := range events {
		if e.Turn != turn {
			continue
		}
		switch e.Type {
		case core.TypeMessageAssistant:
			var data core.MessageData
			if json.Unmarshal(e.Payload, &data) == nil {
				for _, p := range data.Message.Parts {
					if p.Kind == core.PartToolCall && p.Call != nil {
						calls = append(calls, callInfo{id: p.Call.ID, callID: p.Call.ID, name: p.Call.Name})
						_ = p.Call
					}
				}
			}
		case core.TypeToolStarted:
			var data core.ToolStartedData
			if json.Unmarshal(e.Payload, &data) == nil {
				started[data.Call] = true
			}
		case core.TypeToolFinished:
			var data core.ToolFinishedData
			if json.Unmarshal(e.Payload, &data) == nil {
				finished[data.Call] = true
			}
		case core.TypeToolDecided:
			var data core.ToolDecidedData
			if json.Unmarshal(e.Payload, &data) == nil {
				for i := range calls {
					if calls[i].callID == data.Call {
						calls[i].effects = data.Reason
					}
				}
			}
		}
	}
	return calls, started, finished
}

// pendingInteractions returns unresolved interactions requested in the turn.
func pendingInteractions(events []core.SessionEvent, turn core.TurnID) []core.InteractionID {
	pending := map[core.InteractionID]bool{}
	for _, e := range events {
		switch e.Type {
		case core.TypeInteractionRequested:
			var data core.InteractionRequestedData
			if json.Unmarshal(e.Payload, &data) == nil {
				pending[data.Interaction.ID] = true
			}
		case core.TypeInteractionResolved:
			var data core.InteractionResolvedData
			if json.Unmarshal(e.Payload, &data) == nil {
				delete(pending, data.ID)
			}
		}
	}
	out := make([]core.InteractionID, 0, len(pending))
	for id := range pending {
		out = append(out, id)
	}
	return out
}
