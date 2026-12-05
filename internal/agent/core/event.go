package core

import (
	"encoding/json"
	"time"
)

// EventType is the discriminator of one session event. The vocabulary follows
// ZCode's SessionEventType: session, turn, message, model, tool, permission,
// compact, subagent, and system lifecycle.
type EventType string

const (
	// Session lifecycle.
	EventSessionCreated   EventType = "session_created"
	EventSessionResumed   EventType = "session_resumed"
	EventSessionForked    EventType = "session_forked"
	EventSessionCompacted EventType = "session_compacted"
	EventSessionEnded     EventType = "session_ended"

	// Turn lifecycle.
	EventTurnStarted     EventType = "turn_started"
	EventTurnInput       EventType = "turn_input_received"
	EventTurnComplete    EventType = "turn_complete"
	EventTurnError       EventType = "turn_error"
	EventTurnSteerQueued EventType = "turn_steer_queued"
	EventTurnSteerDrain  EventType = "turn_steer_drained"
	EventTurnSteerReject EventType = "turn_steer_rejected"
	EventTurnSteerDrop   EventType = "turn_steer_discarded"

	// Messages.
	EventUserMessage      EventType = "user_message"
	EventAssistantMessage EventType = "assistant_message"
	EventSystemMessage    EventType = "system_message"

	// Model.
	EventModelSelected  EventType = "model_selected"
	EventModelRequest   EventType = "model_request"
	EventModelStreaming EventType = "model_streaming"
	EventModelComplete  EventType = "model_complete"
	EventModelError     EventType = "model_error"

	// Tools.
	EventToolScheduled   EventType = "tool_call_scheduled"
	EventToolStarted     EventType = "tool_call_started"
	EventToolProgress    EventType = "tool_call_progress"
	EventToolResult      EventType = "tool_call_result"
	EventToolError       EventType = "tool_call_error"
	EventToolBatchDone   EventType = "tool_batch_complete"
	EventToolSkipped     EventType = "tool_call_skipped"
	EventToolSearchIndex EventType = "tool_search_indexed"

	// Permissions.
	EventPermissionRequested EventType = "permission_requested"
	EventPermissionResolved  EventType = "permission_resolved"
	EventPermissionDenied    EventType = "permission_denied"

	// Context / state management.
	EventCompactStarted  EventType = "compact_started"
	EventCompactProgress EventType = "compact_progress"
	EventCompactBoundary EventType = "compact_boundary"
	EventCompactSummary  EventType = "compact_summary"
	EventCompactDone     EventType = "compact_completed"
	EventCompactFailed   EventType = "compact_failed"
	EventMicrocompact    EventType = "microcompact_boundary"
	EventRewind          EventType = "rewind_triggered"
	EventCheckpoint      EventType = "checkpoint_created"

	// Subagents.
	EventSubagentSpawned EventType = "subagent_spawned"
	EventSubagentMessage EventType = "subagent_message"
	EventSubagentStopped EventType = "subagent_stopped"

	// System.
	EventInterrupt EventType = "interrupt"
	EventCancel    EventType = "cancel"
	EventResume    EventType = "resume"
	EventError     EventType = "error"
	EventHook      EventType = "hook_result"
)

// Event is one immutable entry of a session's append-only log. Sequence is
// assigned by the store; every other field is set by the emitter.
type Event struct {
	ID         string          `json:"id"`
	SessionID  string          `json:"session_id"`
	TurnID     string          `json:"turn_id,omitempty"`
	Type       EventType       `json:"type"`
	Timestamp  time.Time       `json:"timestamp"`
	TraceID    string          `json:"trace_id"`
	Sequence   int64           `json:"sequence"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Visibility string          `json:"visibility,omitempty"` // ui, model, internal
	Source     string          `json:"source,omitempty"`     // main, subagent, compact, hook
}

// EventStore is the append-only persistence port. The SQLite implementation
// lives in internal/agent/session; tests use the in-memory implementation in
// the same package.
type EventStore interface {
	Append(Event) (Event, error)
	List(sessionID string) ([]Event, error)
	ListAfter(sessionID string, sequence int64) ([]Event, error)
	LatestSequence(sessionID string) (int64, error)
	DeleteSession(sessionID string) error
}

// NewEvent constructs an event with a fresh id and timestamp. The store fills
// Sequence on Append.
func NewEvent(sessionID, turnID string, traceID TraceID, typ EventType, payload any) Event {
	return Event{
		ID:        NewEventID().S(),
		SessionID: sessionID,
		TurnID:    turnID,
		Type:      typ,
		Timestamp: time.Now(),
		TraceID:   traceID.S(),
		Payload:   EncodePayload(payload),
	}
}

// EncodePayload marshals v, returning nil for nil or unmarshalable values.
// Event payloads are diagnostic and replay data; a bad payload must never stop
// the turn.
func EncodePayload(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return raw
}

// DecodePayload unmarshals an event payload into v, ignoring malformed data.
func DecodePayload(e Event, v any) {
	if len(e.Payload) == 0 || v == nil {
		return
	}
	_ = json.Unmarshal(e.Payload, v)
}

// --- Payloads -------------------------------------------------------------

// SessionPayload is used by session lifecycle events.
type SessionPayload struct {
	Mode          string `json:"mode,omitempty"`
	ContextWindow int    `json:"context_window,omitempty"`
	ParentID      string `json:"parent_id,omitempty"`
	ForkPoint     int64  `json:"fork_point,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

// TurnStartedPayload starts a turn.
type TurnStartedPayload struct {
	TurnNumber int    `json:"turn_number"`
	Input      string `json:"input"`
	InputSize  int    `json:"input_size,omitempty"`
	Source     string `json:"source,omitempty"`
}

// TurnCompletePayload closes a turn.
type TurnCompletePayload struct {
	Response      string `json:"response,omitempty"`
	TokenCount    int    `json:"token_count,omitempty"`
	ToolCallCount int    `json:"tool_call_count,omitempty"`
	DurationMS    int64  `json:"duration_ms,omitempty"`
	ResultType    string `json:"result_type,omitempty"`
}

// TurnErrorPayload reports a failed turn.
type TurnErrorPayload struct {
	Error     ErrorPayload `json:"error"`
	TurnPhase string       `json:"turn_phase,omitempty"`
}

// ErrorPayload is the serializable form of a failure.
type ErrorPayload struct {
	Type      string `json:"type"`
	Message   string `json:"message"`
	Code      string `json:"code,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

// MessagePayload describes one conversation message.
type MessagePayload struct {
	MessageID string `json:"message_id"`
	Role      string `json:"role"`
	Text      string `json:"text,omitempty"`
	Parts     int    `json:"parts,omitempty"`
	Status    string `json:"status,omitempty"`
	Model     string `json:"model,omitempty"`
}

// ModelSelectedPayload records model role resolution.
type ModelSelectedPayload struct {
	Role      string `json:"role"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model"`
	ProfileID string `json:"profile_id,omitempty"`
	Source    string `json:"source,omitempty"`
}

// ModelRequestPayload records one provider request.
type ModelRequestPayload struct {
	Model         string `json:"model"`
	MessageCount  int    `json:"message_count"`
	ToolCount     int    `json:"tool_count"`
	EstimatedIn   int    `json:"estimated_input_tokens"`
	ContextWindow int    `json:"context_window,omitempty"`
	Attempt       int    `json:"attempt,omitempty"`
}

// ModelStreamingPayload reports stream progress.
type ModelStreamingPayload struct {
	TextChars      int `json:"text_chars,omitempty"`
	ReasoningChars int `json:"reasoning_chars,omitempty"`
	ToolCalls      int `json:"tool_calls,omitempty"`
}

// ModelCompletePayload closes a model call.
type ModelCompletePayload struct {
	Model       string `json:"model"`
	InputToken  int    `json:"input_tokens"`
	OutputToken int    `json:"output_tokens"`
	StopReason  string `json:"stop_reason,omitempty"`
	DurationMS  int64  `json:"duration_ms,omitempty"`
}

// ModelErrorPayload reports a provider failure.
type ModelErrorPayload struct {
	Error     ErrorPayload `json:"error"`
	Attempt   int          `json:"attempt,omitempty"`
	WillRetry bool         `json:"will_retry,omitempty"`
}

// ToolScheduledPayload records the execution plan.
type ToolScheduledPayload struct {
	ToolCallID     string     `json:"tool_call_id"`
	ToolName       string     `json:"tool_name"`
	Input          string     `json:"input,omitempty"`
	Dependencies   []string   `json:"dependencies,omitempty"`
	ParallelGroup  int        `json:"parallel_group,omitempty"`
	CanRunParallel bool       `json:"can_run_parallel"`
	ExecutionOrder []string   `json:"execution_order,omitempty"`
	ParallelGroups [][]string `json:"parallel_groups,omitempty"`
}

// ToolStartedPayload records tool execution start.
type ToolStartedPayload struct {
	ToolCallID string `json:"tool_call_id"`
	ToolName   string `json:"tool_name"`
	Permission string `json:"permission,omitempty"`
	Risk       string `json:"risk,omitempty"`
}

// ToolProgressPayload is a lightweight heartbeat.
type ToolProgressPayload struct {
	ToolCallID string `json:"tool_call_id"`
	ToolName   string `json:"tool_name"`
	Message    string `json:"message,omitempty"`
	Bytes      int    `json:"bytes,omitempty"`
}

// ToolResultPayload records a settled tool call.
type ToolResultPayload struct {
	ToolCallID   string `json:"tool_call_id"`
	ToolName     string `json:"tool_name"`
	Success      bool   `json:"success"`
	Content      string `json:"content,omitempty"`
	Display      string `json:"display,omitempty"`
	ArtifactPath string `json:"artifact_path,omitempty"`
	DurationMS   int64  `json:"duration_ms,omitempty"`
	OutputSize   int    `json:"output_size,omitempty"`
	Truncated    bool   `json:"truncated,omitempty"`
}

// ToolErrorPayload records a failed tool call.
type ToolErrorPayload struct {
	ToolCallID string       `json:"tool_call_id"`
	ToolName   string       `json:"tool_name"`
	Error      ErrorPayload `json:"error"`
	DurationMS int64        `json:"duration_ms,omitempty"`
}

// ToolBatchPayload closes one parallel group / batch.
type ToolBatchPayload struct {
	GroupIndex int      `json:"group_index"`
	ToolIDs    []string `json:"tool_ids"`
	Success    int      `json:"success"`
	Failed     int      `json:"failed"`
}

// PermissionRequestedPayload describes an ask decision.
type PermissionRequestedPayload struct {
	RequestID  string `json:"request_id"`
	ToolCallID string `json:"tool_call_id"`
	ToolName   string `json:"tool_name"`
	RiskLevel  string `json:"risk_level"`
	Reason     string `json:"reason"`
	RuleID     string `json:"rule_id,omitempty"`
	Input      string `json:"input,omitempty"`
	Mode       string `json:"mode,omitempty"`
	SideEffect string `json:"side_effect,omitempty"`
}

// PermissionResolvedPayload records the user's answer.
type PermissionResolvedPayload struct {
	RequestID      string `json:"request_id"`
	ToolCallID     string `json:"tool_call_id"`
	Decision       string `json:"decision"` // allow, deny, modify, escalate
	Reason         string `json:"reason,omitempty"`
	ModifiedInput  string `json:"modified_input,omitempty"`
	Remember       bool   `json:"remember,omitempty"`
	Scope          string `json:"scope,omitempty"`
	ResolvedAtUnix int64  `json:"resolved_at,omitempty"`
}

// PermissionDeniedPayload records a synchronous policy denial.
type PermissionDeniedPayload struct {
	ToolCallID string `json:"tool_call_id"`
	ToolName   string `json:"tool_name"`
	Reason     string `json:"reason"`
	RuleID     string `json:"rule_id,omitempty"`
}

// CompactPayload covers the compact lifecycle.
type CompactPayload struct {
	Trigger        string `json:"trigger"` // auto, manual, reactive, partial, session_memory
	Phase          string `json:"phase,omitempty"`
	TokensBefore   int    `json:"tokens_before,omitempty"`
	TokensAfter    int    `json:"tokens_after,omitempty"`
	MessagesBefore int    `json:"messages_before,omitempty"`
	MessagesAfter  int    `json:"messages_after,omitempty"`
	BoundaryID     string `json:"boundary_id,omitempty"`
	SummaryID      string `json:"summary_id,omitempty"`
	Summary        string `json:"summary,omitempty"`
	KeptFrom       int64  `json:"kept_from,omitempty"`
	DroppedThrough int64  `json:"dropped_through,omitempty"`
	Retryable      bool   `json:"retryable,omitempty"`
	Error          string `json:"error,omitempty"`
}

// MicrocompactPayload records local tool-result cleanup.
type MicrocompactPayload struct {
	Trigger        string   `json:"trigger"`
	Strategy       string   `json:"strategy"`
	TokensBefore   int      `json:"tokens_before"`
	TokensAfter    int      `json:"tokens_after"`
	ClearedToolIDs []string `json:"cleared_tool_ids,omitempty"`
	KeptToolIDs    []string `json:"kept_tool_ids,omitempty"`
}

// SteerPayload records steering queue transitions.
type SteerPayload struct {
	PendingInputID string `json:"pending_input_id"`
	TurnID         string `json:"turn_id,omitempty"`
	InputPreview   string `json:"input_preview,omitempty"`
	InputSize      int    `json:"input_size,omitempty"`
	QueueLength    int    `json:"queue_length,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// RewindPayload records a rewind.
type RewindPayload struct {
	ToMessageID string `json:"to_message_id"`
	ToSequence  int64  `json:"to_sequence,omitempty"`
	Scope       string `json:"scope,omitempty"` // conversation, files, both
	Reason      string `json:"reason,omitempty"`
}

// CheckpointPayload records a file checkpoint.
type CheckpointPayload struct {
	CheckpointID string `json:"checkpoint_id"`
	MessageID    string `json:"message_id"`
	Sequence     int64  `json:"sequence"`
	Files        int    `json:"files,omitempty"`
	Path         string `json:"path,omitempty"`
}

// SubagentSpawnedPayload records a delegated agent.
type SubagentSpawnedPayload struct {
	AgentID        string `json:"agent_id"`
	AgentType      string `json:"agent_type"`
	ParentToolID   string `json:"parent_tool_call_id,omitempty"`
	ChildSessionID string `json:"child_session_id,omitempty"`
	Description    string `json:"description,omitempty"`
	Background     bool   `json:"background,omitempty"`
	Resumed        bool   `json:"resumed,omitempty"`
	Model          string `json:"model,omitempty"`
}

// SubagentMessagePayload mirrors a child message into the parent log.
type SubagentMessagePayload struct {
	AgentID string `json:"agent_id"`
	Role    string `json:"role"`
	Text    string `json:"text,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Status  string `json:"status,omitempty"`
	CallID  string `json:"call_id,omitempty"`
}

// SubagentStoppedPayload records a terminal child state.
type SubagentStoppedPayload struct {
	AgentID    string `json:"agent_id"`
	Status     string `json:"status"` // completed, failed, cancelled, killed
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	ToolUses   int    `json:"tool_uses,omitempty"`
	Tokens     int    `json:"tokens,omitempty"`
	Initiator  string `json:"initiator,omitempty"` // model, user, system
}

// InterruptPayload records a stop/cancel/resume.
type InterruptPayload struct {
	Reason   string `json:"reason,omitempty"`
	HadTools bool   `json:"had_tools,omitempty"`
	Phase    string `json:"phase,omitempty"`
}

// HookPayload records one hook outcome.
type HookPayload struct {
	HookEvent  string `json:"hook_event"`
	ToolCallID string `json:"tool_call_id,omitempty"`
	ToolName   string `json:"tool_name,omitempty"`
	Decision   string `json:"decision,omitempty"`
	Reason     string `json:"reason,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Source     string `json:"source,omitempty"`
}
