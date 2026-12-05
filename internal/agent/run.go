package agent

import (
	"context"
	"errors"
	"strings"

	"poietica/internal/agent/runtime"
	"poietica/internal/domain"
)

// runLoop is one user turn: the runtime streams a reply, runs requested
// tools, repeats until the model stops asking for tools or the step budget is
// spent, then the engine records the terminal state.
func (e *Engine) runLoop(ctx context.Context, lr *liveRun) {
	if _, err := e.store.CreateRun(lr.run); err != nil {
		e.finish(lr, domain.RunFailed, "could not record the run: "+err.Error())
		return
	}
	host := newRunHost(e, lr)
	out := runtime.New(host).Run(ctx)
	lr.run.Steps = out.Steps
	lr.usage = out.Usage
	switch out.Status {
	case domain.RunCompleted:
		e.finish(lr, domain.RunCompleted, "")
	case domain.RunCancelled:
		e.finish(lr, domain.RunCancelled, out.Error)
	default:
		e.fail(lr, errors.New(out.Error))
	}
}

// updateToolCall updates a tool call status on a stored assistant message.
func (e *Engine) updateToolCall(assistantID string, call *domain.ToolCall) {
	msg, err := e.store.GetMessage(assistantID)
	if err != nil {
		return
	}
	for _, p := range msg.Parts {
		if p.ToolCall != nil && p.ToolCall.ID == call.ID {
			copied := *call
			*p.ToolCall = copied
		}
	}
	_ = e.store.UpdateMessage(msg)
	e.notify(msg.ThreadID)
}

// appendToolResult adds the model-visible tool output message.
func (e *Engine) appendToolResult(lr *liveRun, call *domain.ToolCall, text string) {
	text = limit(text, 60_000)
	_, _ = e.store.AppendMessage(domain.Message{
		ThreadID: lr.threadID,
		Role:     domain.RoleTool,
		Parts: []domain.Part{{
			Kind:       domain.PartToolResult,
			Text:       text,
			ToolCallID: call.ID,
			ToolName:   call.Name,
		}},
		Status: domain.MessageComplete,
	})
	e.notify(lr.threadID)
}

// fail records an error message and closes the run.
func (e *Engine) fail(lr *liveRun, err error) {
	if err == nil {
		err = errors.New("unknown error")
	}
	_, _ = e.store.AppendMessage(domain.Message{
		ThreadID: lr.threadID,
		Role:     domain.RoleAssistant,
		Parts:    []domain.Part{{Kind: domain.PartError, Text: err.Error()}},
		Status:   domain.MessageError,
	})
	e.finish(lr, domain.RunFailed, err.Error())
}

func limit(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "\n… truncated"
}
