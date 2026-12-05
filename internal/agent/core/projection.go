package core

import "time"

// SessionStatus is the projection-level lifecycle of a conversation.
type SessionStatus string

const (
	StatusIdle      SessionStatus = "idle"
	StatusRunning   SessionStatus = "running"
	StatusWaiting   SessionStatus = "waiting"
	StatusPaused    SessionStatus = "paused"
	StatusCompleted SessionStatus = "completed"
	StatusError     SessionStatus = "error"
)

// ToolCallStatus is the projection-level lifecycle of one tool call.
type ToolCallStatus string

const (
	ToolScheduled         ToolCallStatus = "scheduled"
	ToolWaitingPermission ToolCallStatus = "waiting_permission"
	ToolPermissionDenied  ToolCallStatus = "permission_denied"
	ToolRunning           ToolCallStatus = "running"
	ToolCompleted         ToolCallStatus = "completed"
	ToolFailed            ToolCallStatus = "failed"
)

// PendingPermission is an approval waiting for a client answer.
type PendingPermission struct {
	RequestID   string    `json:"request_id"`
	ToolCallID  string    `json:"tool_call_id"`
	ToolName    string    `json:"tool_name"`
	RiskLevel   string    `json:"risk_level"`
	Reason      string    `json:"reason,omitempty"`
	RuleID      string    `json:"rule_id,omitempty"`
	RequestedAt time.Time `json:"requested_at"`
}

// PendingSteerInput is a user message queued into an active turn.
type PendingSteerInput struct {
	PendingInputID string    `json:"pending_input_id"`
	Input          string    `json:"input"`
	Preview        string    `json:"input_preview"`
	Size           int       `json:"input_size"`
	QueuedAt       time.Time `json:"queued_at"`
	TargetTurnID   string    `json:"target_turn_id"`
	TraceID        string    `json:"trace_id,omitempty"`
}

// ActiveToolCall is a tool call currently scheduled or executing.
type ActiveToolCall struct {
	ToolCallID string         `json:"tool_call_id"`
	ToolName   string         `json:"tool_name"`
	Status     ToolCallStatus `json:"status"`
	Group      int            `json:"group,omitempty"`
	StartedAt  time.Time      `json:"started_at,omitempty"`
}

// ErrorInfo is the last recorded failure.
type ErrorInfo struct {
	Type      string `json:"type"`
	Message   string `json:"message"`
	Code      string `json:"code,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

// SessionProjection is the folded view of a session's event log. It is what
// the UI, the permission broker, and resume logic read; the log stays the
// source of truth.
type SessionProjection struct {
	ID        string        `json:"id"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
	Mode      string        `json:"mode"`
	Status    SessionStatus `json:"status"`

	TurnCount       int `json:"turn_count"`
	TotalTokenCount int `json:"total_token_count"`
	ContextUsed     int `json:"context_used"`
	ContextWindow   int `json:"context_window"`

	PendingPermissions []PendingPermission `json:"pending_permissions,omitempty"`
	PendingSteerInputs []PendingSteerInput `json:"pending_steer_inputs,omitempty"`
	ActiveToolCalls    []ActiveToolCall    `json:"active_tool_calls,omitempty"`

	CurrentTurnID string     `json:"current_turn_id,omitempty"`
	LastError     *ErrorInfo `json:"last_error,omitempty"`
	LastActivity  time.Time  `json:"last_activity,omitempty"`
}

// Reducer folds session events into a projection. It is pure: the same log
// always produces the same projection, which is what makes replay, resume and
// fork trustworthy.
type Reducer struct{}

// Reduce folds a full event log.
func (Reducer) Reduce(events []Event) SessionProjection {
	var p SessionProjection
	for _, e := range events {
		p = (Reducer{}).Apply(p, e)
	}
	return p
}

// Apply folds one event.
func (Reducer) Apply(p SessionProjection, e Event) SessionProjection {
	if p.ID == "" {
		p.ID = e.SessionID
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = e.Timestamp
	}
	if e.Timestamp.After(p.UpdatedAt) {
		p.UpdatedAt = e.Timestamp
	}
	p.LastActivity = e.Timestamp

	switch e.Type {
	case EventSessionCreated:
		var pl SessionPayload
		DecodePayload(e, &pl)
		p.Mode = pl.Mode
		p.ContextWindow = pl.ContextWindow
		p.Status = StatusIdle

	case EventSessionResumed:
		p.Status = StatusIdle

	case EventSessionForked:
		var pl SessionPayload
		DecodePayload(e, &pl)
		p.Status = StatusIdle
		p.Mode = pl.Mode

	case EventSessionEnded:
		p.Status = StatusCompleted
		p.ActiveToolCalls = nil
		p.PendingPermissions = nil
		p.PendingSteerInputs = nil

	case EventTurnStarted:
		var pl TurnStartedPayload
		DecodePayload(e, &pl)
		p.TurnCount = pl.TurnNumber
		if p.TurnCount <= 0 {
			p.TurnCount++
		}
		p.CurrentTurnID = e.TurnID
		p.Status = StatusRunning
		p.LastError = nil

	case EventTurnComplete:
		var pl TurnCompletePayload
		DecodePayload(e, &pl)
		p.Status = StatusIdle
		p.CurrentTurnID = ""
		p.TotalTokenCount += pl.TokenCount
		p.ActiveToolCalls = nil
		p.PendingPermissions = nil
		p.PendingSteerInputs = nil

	case EventTurnError:
		var pl TurnErrorPayload
		DecodePayload(e, &pl)
		p.Status = StatusError
		p.CurrentTurnID = ""
		p.LastError = &ErrorInfo{Type: pl.Error.Type, Message: pl.Error.Message, Code: pl.Error.Code, Retryable: pl.Error.Retryable}
		p.ActiveToolCalls = nil
		p.PendingPermissions = nil
		p.PendingSteerInputs = nil

	case EventModelComplete:
		var pl ModelCompletePayload
		DecodePayload(e, &pl)
		p.TotalTokenCount += pl.InputToken + pl.OutputToken
		p.ContextUsed = pl.InputToken

	case EventCompactDone:
		var pl CompactPayload
		DecodePayload(e, &pl)
		if pl.TokensAfter > 0 {
			p.ContextUsed = pl.TokensAfter
		}

	case EventTurnSteerQueued:
		var pl SteerPayload
		DecodePayload(e, &pl)
		p.PendingSteerInputs = append(p.PendingSteerInputs, PendingSteerInput{
			PendingInputID: pl.PendingInputID,
			Preview:        pl.InputPreview,
			Size:           pl.InputSize,
			QueuedAt:       e.Timestamp,
			TargetTurnID:   pl.TurnID,
			TraceID:        e.TraceID,
		})

	case EventTurnSteerDrain:
		var pl SteerPayload
		DecodePayload(e, &pl)
		p.PendingSteerInputs = removeSteer(p.PendingSteerInputs, pl.PendingInputID)

	case EventTurnSteerReject, EventTurnSteerDrop:
		var pl SteerPayload
		DecodePayload(e, &pl)
		p.PendingSteerInputs = removeSteer(p.PendingSteerInputs, pl.PendingInputID)

	case EventToolScheduled:
		var pl ToolScheduledPayload
		DecodePayload(e, &pl)
		p.ActiveToolCalls = upsertTool(p.ActiveToolCalls, ActiveToolCall{
			ToolCallID: pl.ToolCallID, ToolName: pl.ToolName,
			Status: ToolScheduled, Group: pl.ParallelGroup,
		})

	case EventToolStarted:
		var pl ToolStartedPayload
		DecodePayload(e, &pl)
		p.ActiveToolCalls = upsertTool(p.ActiveToolCalls, ActiveToolCall{
			ToolCallID: pl.ToolCallID, ToolName: pl.ToolName,
			Status: ToolRunning, StartedAt: e.Timestamp,
		})

	case EventToolResult:
		var pl ToolResultPayload
		DecodePayload(e, &pl)
		status := ToolCompleted
		if !pl.Success {
			status = ToolFailed
		}
		p.ActiveToolCalls = setToolStatus(p.ActiveToolCalls, pl.ToolCallID, status)

	case EventToolError:
		var pl ToolErrorPayload
		DecodePayload(e, &pl)
		p.ActiveToolCalls = setToolStatus(p.ActiveToolCalls, pl.ToolCallID, ToolFailed)

	case EventToolSkipped:
		var pl ToolErrorPayload
		DecodePayload(e, &pl)
		p.ActiveToolCalls = setToolStatus(p.ActiveToolCalls, pl.ToolCallID, ToolFailed)

	case EventToolBatchDone:
		p.ActiveToolCalls = nil

	case EventPermissionRequested:
		var pl PermissionRequestedPayload
		DecodePayload(e, &pl)
		p.PendingPermissions = append(p.PendingPermissions, PendingPermission{
			RequestID: pl.RequestID, ToolCallID: pl.ToolCallID, ToolName: pl.ToolName,
			RiskLevel: pl.RiskLevel, Reason: pl.Reason, RuleID: pl.RuleID, RequestedAt: e.Timestamp,
		})
		p.Status = StatusWaiting
		p.ActiveToolCalls = setToolStatus(p.ActiveToolCalls, pl.ToolCallID, ToolWaitingPermission)

	case EventPermissionResolved:
		var pl PermissionResolvedPayload
		DecodePayload(e, &pl)
		p.PendingPermissions = removePermission(p.PendingPermissions, pl.RequestID)
		if len(p.PendingPermissions) == 0 {
			p.Status = StatusRunning
		}
		if pl.Decision == "deny" {
			p.ActiveToolCalls = setToolStatus(p.ActiveToolCalls, pl.ToolCallID, ToolPermissionDenied)
		}

	case EventPermissionDenied:
		var pl PermissionDeniedPayload
		DecodePayload(e, &pl)
		p.ActiveToolCalls = setToolStatus(p.ActiveToolCalls, pl.ToolCallID, ToolPermissionDenied)

	case EventInterrupt, EventCancel:
		p.Status = StatusIdle
		p.ActiveToolCalls = nil
		p.PendingPermissions = nil
		p.PendingSteerInputs = nil
	}
	return p
}

func removePermission(in []PendingPermission, id string) []PendingPermission {
	out := in[:0]
	for _, p := range in {
		if p.RequestID != id {
			out = append(out, p)
		}
	}
	return out
}

func removeSteer(in []PendingSteerInput, id string) []PendingSteerInput {
	out := in[:0]
	for _, p := range in {
		if p.PendingInputID != id {
			out = append(out, p)
		}
	}
	return out
}

func upsertTool(in []ActiveToolCall, call ActiveToolCall) []ActiveToolCall {
	for i := range in {
		if in[i].ToolCallID == call.ToolCallID {
			if call.ToolName != "" {
				in[i].ToolName = call.ToolName
			}
			if call.Status != "" {
				in[i].Status = call.Status
			}
			if call.Group != 0 {
				in[i].Group = call.Group
			}
			if !call.StartedAt.IsZero() {
				in[i].StartedAt = call.StartedAt
			}
			return in
		}
	}
	return append(in, call)
}

func setToolStatus(in []ActiveToolCall, id string, status ToolCallStatus) []ActiveToolCall {
	for i := range in {
		if in[i].ToolCallID == id {
			in[i].Status = status
		}
	}
	return in
}
