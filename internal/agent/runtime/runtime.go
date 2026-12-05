// Package runtime is the turn loop: it gathers context, calls the model,
// streams the reply, schedules and executes tools, injects results, drains
// steering input, compacts context, and records events.
//
// It depends on the host for persistence and UI projection, on execution for
// tools, on compact for context management, and on providers for transport.
// This is the Go counterpart of ZCode's AgentRuntime / turn loop.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"poietica/internal/agent/compact"
	"poietica/internal/agent/core"
	"poietica/internal/agent/execution"
	"poietica/internal/agent/providers"
	"poietica/internal/domain"
	"poietica/internal/tools"
)

// Host is the runtime's environment: persistence, live projection, model
// construction, tools, and event recording. The desktop engine implements it.
type Host interface {
	SessionID() string
	RunID() string
	Thread() domain.Thread
	Messages() ([]domain.Message, error)
	AppendMessage(domain.Message) (domain.Message, error)

	BeginAssistant(model string)
	AppendText(text string)
	AppendReasoning(text string)
	StartToolCall(index int, id, name string)
	DeltaToolCall(index int, delta string)
	EndToolCall(index int, id, name, args string)
	FinishAssistant(status domain.MessageStatus) (domain.Message, error)
	UpdateToolCall(assistantID string, call *domain.ToolCall)
	AppendToolResult(call *domain.ToolCall, text string)

	SetStatus(domain.RunStatus)
	Notify()

	Model() (providers.Client, domain.Profile, error)
	MaxTokens(domain.Profile) int
	SystemPrompt() string
	Tools() []tools.Tool
	Executor() *execution.Executor
	Compactor() *compact.Service
	ContextWindow() int
	MaxSteps() int
	RecordUsage(domain.UsageRecord)
	ConsumeSteer() bool
	RecordEvent(core.EventType, any)
}

// Outcome is how a turn ended.
type Outcome struct {
	Status domain.RunStatus
	Error  string
	Steps  int
	Usage  domain.Usage
}

// Runtime executes one turn for one host.
type Runtime struct {
	Host Host
	turn *core.TurnMachine
}

// New returns a runtime bound to host.
func New(host Host) *Runtime { return &Runtime{Host: host} }

// Run executes the loop until the model stops requesting tools, a steer is
// drained into another round, the step budget is spent, or the context ends.
func (r *Runtime) Run(ctx context.Context) Outcome {
	sessionID := r.Host.SessionID()
	traceID := core.NewTraceID()
	r.turn = core.NewTurnMachine(sessionID, 1, "", traceID)
	_ = r.turn.Start()
	turnID := r.turn.State().ID
	out := Outcome{Status: domain.RunRunning}
	r.Host.RecordEvent(core.EventTurnStarted, core.TurnStartedPayload{TurnNumber: 1, Input: ""})

	maxSteps := r.Host.MaxSteps()
	for step := 0; ; step++ {
		if err := ctx.Err(); err != nil {
			out.Status = domain.RunCancelled
			out.Error = "Stopped"
			out.Steps = step
			if r.turn != nil {
				_ = r.turn.Complete("", core.ResultCancelled)
			}
			r.Host.RecordEvent(core.EventCancel, core.InterruptPayload{Reason: "context cancelled"})
			return out
		}
		if maxSteps > 0 && step >= maxSteps {
			out.Status = domain.RunFailed
			out.Error = fmt.Sprintf("turn reached its safety limit of %d model rounds; raise it in Settings → Agent", maxSteps)
			out.Steps = step
			return out
		}
		out.Steps = step + 1
		r.Host.SetStatus(domain.RunRunning)

		msgs, err := r.Host.Messages()
		if err != nil {
			return r.failed(out, err)
		}
		history := NewHistory(msgs)
		providerMsgs := history.Messages()
		providerMsgs = r.compact(ctx, sessionID, turnID, providerMsgs, &out)

		client, profile, err := r.Host.Model()
		if err != nil {
			return r.failed(out, fmt.Errorf("no model profile: %w", err))
		}
		r.Host.RecordEvent(core.EventModelSelected, core.ModelSelectedPayload{
			Role: "main", Provider: string(profile.Kind), Model: profile.Model, ProfileID: profile.ID,
		})
		req := providers.Request{
			Model: profile.Model, System: r.Host.SystemPrompt(),
			Messages: providerMsgs, Tools: providerTools(r.Host.Tools()),
			MaxTokens: r.Host.MaxTokens(profile), Temperature: profile.Temperature,
		}
		// A thread keeps its level across model switches only while the new
		// model still knows it; otherwise the provider's default applies.
		if effort := r.Host.Thread().Effort; effort != "" && profile.SupportsEffort(effort) {
			req.ReasoningEffort = effort
		}
		_ = r.turn.StartModelRequest(profile.Model, len(providerMsgs), len(req.Tools))
		r.Host.RecordEvent(core.EventModelRequest, core.ModelRequestPayload{
			Model: profile.Model, MessageCount: len(providerMsgs), ToolCount: len(req.Tools),
		})
		stream, err := r.openStream(ctx, client, req)
		if err != nil && isContextOverflow(err) {
			// Reactive compaction: the provider rejected the request because
			// the context was too large. Compact once and retry this step.
			providerMsgs = r.compactTrigger(ctx, sessionID, turnID, providerMsgs, &out, compact.TriggerReactive)
			req.Messages = providerMsgs
			stream, err = r.openStream(ctx, client, req)
		}
		if err != nil {
			if ctx.Err() != nil {
				out.Status = domain.RunCancelled
				out.Error = "Stopped"
				return out
			}
			return r.failed(out, fmt.Errorf("model request: %w", err))
		}

		r.Host.BeginAssistant(profile.Model)
		usage, streamErr := r.consume(stream)
		out.Usage.Input += usage.Input
		out.Usage.Output += usage.Output
		if usage.Input > 0 || usage.Output > 0 {
			r.Host.RecordUsage(domain.UsageRecord{
				ThreadID: sessionID, RunID: "", ProfileID: profile.ID, Model: profile.Model,
				Usage: usage, CreatedAt: domain.Now(),
			})
		}
		status := domain.MessageComplete
		switch {
		case streamErr != nil:
			status = domain.MessageError
		case ctx.Err() != nil:
			status = domain.MessageCancelled
		}
		stored, finishErr := r.Host.FinishAssistant(status)
		if finishErr != nil {
			return r.failed(out, finishErr)
		}
		if streamErr != nil {
			if ctx.Err() != nil {
				out.Status = domain.RunCancelled
				out.Error = "Stopped"
				return out
			}
			return r.failed(out, streamErr)
		}
		if stored.ID == "" {
			return r.failed(out, errors.New("the model returned an empty response"))
		}
		calls := stored.ToolCalls()
		r.Host.RecordEvent(core.EventModelComplete, core.ModelCompletePayload{
			Model: profile.Model, InputToken: usage.Input, OutputToken: usage.Output,
		})

		if len(calls) == 0 {
			if r.Host.ConsumeSteer() {
				continue
			}
			out.Status = domain.RunCompleted
			_ = r.turn.Complete(stored.Text(), core.ResultSuccess)
			r.Host.RecordEvent(core.EventTurnComplete, core.TurnCompletePayload{
				Response: stored.Text(), TokenCount: out.Usage.Input + out.Usage.Output,
				ResultType: "success",
			})
			return out
		}

		if err := r.runTools(ctx, sessionID, turnID, traceID, stored, calls); err != nil {
			if ctx.Err() != nil {
				out.Status = domain.RunCancelled
				out.Error = "Stopped"
				return out
			}
			return r.failed(out, err)
		}
	}
}

func (r *Runtime) openStream(ctx context.Context, client providers.Client, req providers.Request) (<-chan providers.Event, error) {
	return providers.StreamWithRetry(ctx, client, req)
}

func (r *Runtime) compact(ctx context.Context, sessionID, turnID string, msgs []providers.Message, out *Outcome) []providers.Message {
	return r.compactTrigger(ctx, sessionID, turnID, msgs, out, compact.TriggerAuto)
}

func (r *Runtime) compactTrigger(ctx context.Context, sessionID, turnID string, msgs []providers.Message, out *Outcome, trigger compact.Trigger) []providers.Message {
	svc := r.Host.Compactor()
	window := r.Host.ContextWindow()
	if svc == nil || window <= 0 {
		return msgs
	}
	res, err := svc.Compact(ctx, sessionID, turnID, msgs, window, trigger)
	if err != nil {
		return msgs
	}
	if res.Microcompacted {
		r.Host.RecordEvent(core.EventMicrocompact, core.MicrocompactPayload{
			Trigger: "auto", Strategy: "local_tool_results",
			TokensBefore: res.TokensBefore, TokensAfter: res.TokensAfter,
			ClearedToolIDs: res.ClearedToolIDs, KeptToolIDs: res.KeptToolIDs,
		})
	}
	if res.Boundary != nil {
		r.Host.RecordEvent(core.EventCompactBoundary, core.CompactPayload{
			Trigger: string(res.Boundary.Trigger), BoundaryID: res.Boundary.ID,
			TokensBefore: res.Boundary.TokensBefore, TokensAfter: res.Boundary.TokensAfter,
			MessagesBefore: res.Boundary.MessagesBefore, MessagesAfter: res.Boundary.MessagesAfter,
			Summary: res.Boundary.Summary, KeptFrom: int64(res.Boundary.KeptFrom),
			DroppedThrough: int64(res.Boundary.DroppedThrough),
		})
		r.Host.RecordEvent(core.EventCompactDone, core.CompactPayload{
			Trigger: string(res.Boundary.Trigger), BoundaryID: res.Boundary.ID,
			TokensBefore: res.Boundary.TokensBefore, TokensAfter: res.Boundary.TokensAfter,
		})
	}
	return res.Messages
}

func (r *Runtime) failed(out Outcome, err error) Outcome {
	r.failTurn(err)
	return failed(out, err)
}

func failed(out Outcome, err error) Outcome {
	out.Status = domain.RunFailed
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// failTurn records the terminal error on the turn machine.
// isContextOverflow recognizes the provider errors that mean "compact and
// retry" rather than "fail the turn". Matching is deliberately broad because
// providers word this differently.
func isContextOverflow(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "context") {
		return false
	}
	for _, needle := range []string{"too long", "overflow", "maximum", "exceed", "length", "window"} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func (r *Runtime) failTurn(err error) {
	if r.turn != nil {
		r.turn.Fail(err)
	}
}

func providerTools(list []tools.Tool) []providers.ToolSpec {
	out := make([]providers.ToolSpec, 0, len(list))
	for _, t := range list {
		out = append(out, providers.ToolSpec{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}
	return out
}

// ToProviderMessages converts stored messages to the provider-neutral shape.
// Tool results are emitted one message per part so a call and its result stay
// adjacent.
func ToProviderMessages(msgs []domain.Message) []providers.Message {
	var out []providers.Message
	for _, m := range msgs {
		switch m.Role {
		case domain.RoleUser:
			text := m.Text()
			if text == "" {
				continue
			}
			out = append(out, providers.Message{Role: "user", Content: text})
		case domain.RoleAssistant:
			text := m.Text()
			var calls []providers.ToolCall
			for _, tc := range m.ToolCalls() {
				args := strings.TrimSpace(tc.Arguments)
				if args == "" {
					args = "{}"
				}
				calls = append(calls, providers.ToolCall{ID: tc.ID, Name: tc.Name, Arguments: args})
			}
			if text == "" && len(calls) == 0 {
				continue
			}
			out = append(out, providers.Message{Role: "assistant", Content: text, ToolCalls: calls})
		case domain.RoleTool:
			for _, p := range m.Parts {
				if p.Kind != domain.PartToolResult {
					continue
				}
				out = append(out, providers.Message{
					Role: "tool", Content: p.Text, ToolCallID: p.ToolCallID, Name: p.ToolName,
				})
			}
		}
	}
	return out
}
