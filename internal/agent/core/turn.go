package core

import "time"

// TurnPhase is the explicit state of one turn. The loop is driven by these
// phases rather than by ad-hoc booleans, which is what makes the runtime
// observable and resumable.
type TurnPhase string

const (
	PhaseIdle               TurnPhase = "idle"
	PhaseProcessingInput    TurnPhase = "processing_input"
	PhaseAwaitingModel      TurnPhase = "awaiting_model_response"
	PhaseStreaming          TurnPhase = "streaming"
	PhaseSchedulingTools    TurnPhase = "scheduling_tools"
	PhaseExecutingTools     TurnPhase = "executing_tools"
	PhaseAggregatingResults TurnPhase = "aggregating_results"
	PhaseAwaitingPermission TurnPhase = "awaiting_permission"
	PhaseCompleting         TurnPhase = "completing"
	PhaseError              TurnPhase = "error"
)

// TurnResultType classifies how a turn ended.
type TurnResultType string

const (
	ResultSuccess        TurnResultType = "success"
	ResultMaxTurns       TurnResultType = "error_max_turns"
	ResultMaxBudget      TurnResultType = "error_max_budget"
	ResultExecutionError TurnResultType = "error_during_execution"
	ResultMaxToolCalls   TurnResultType = "error_max_tool_calls"
	ResultCancelled      TurnResultType = "cancelled"
)

// ModelRequestState is the provider request of one model step.
type ModelRequestState struct {
	Model       string  `json:"model"`
	Messages    int     `json:"messages"`
	Tools       int     `json:"tools"`
	Temperature float64 `json:"temperature,omitempty"`
	MaxTokens   int     `json:"max_tokens,omitempty"`
	StopReason  string  `json:"stop_reason,omitempty"`
	Usage       Usage   `json:"usage,omitempty"`
}

// Usage is a token count.
type Usage struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

// ToolCallState is one tool call inside a turn.
type ToolCallState struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Input       string           `json:"input,omitempty"`
	Status      ToolCallStatus   `json:"status"`
	ScheduledAt time.Time        `json:"scheduled_at,omitempty"`
	StartedAt   time.Time        `json:"started_at,omitempty"`
	CompletedAt time.Time        `json:"completed_at,omitempty"`
	Result      *ToolResultState `json:"result,omitempty"`
}

// ToolResultState is the settled result of a tool call.
type ToolResultState struct {
	Success bool   `json:"success"`
	Content string `json:"content,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ToolScheduleState is the persisted execution plan.
type ToolScheduleState struct {
	Items          []ToolScheduleItem `json:"items"`
	ParallelGroups [][]string         `json:"parallel_groups"`
	ExecutionOrder []string           `json:"execution_order"`
}

// PermissionRequestState is an approval waiting inside a turn.
type PermissionRequestState struct {
	RequestID   string    `json:"request_id"`
	ToolCallID  string    `json:"tool_call_id"`
	ToolName    string    `json:"tool_name"`
	RiskLevel   string    `json:"risk_level"`
	Reason      string    `json:"reason,omitempty"`
	RequestedAt time.Time `json:"requested_at"`
}

// PermissionResultState is a resolved approval.
type PermissionResultState struct {
	RequestID     string    `json:"request_id"`
	ToolCallID    string    `json:"tool_call_id"`
	Decision      string    `json:"decision"` // allow, deny, modify, escalate
	Reason        string    `json:"reason,omitempty"`
	ModifiedInput string    `json:"modified_input,omitempty"`
	ResolvedAt    time.Time `json:"resolved_at"`
}

// TurnErrorState is a typed failure recorded on the turn.
type TurnErrorState struct {
	Type        string `json:"type"`
	Message     string `json:"message"`
	Code        string `json:"code,omitempty"`
	Recoverable bool   `json:"recoverable"`
	Retryable   bool   `json:"retryable"`
}

// TurnState is the full state of one turn. The runtime mutates it only through
// TurnMachine, so phase and payloads cannot drift apart.
type TurnState struct {
	ID         string    `json:"id"`
	SessionID  string    `json:"session_id"`
	TurnNumber int       `json:"turn_number"`
	Phase      TurnPhase `json:"phase"`
	TraceID    string    `json:"trace_id"`
	Input      string    `json:"input"`

	ModelRequest     *ModelRequestState `json:"model_request,omitempty"`
	StreamingContent string             `json:"streaming_content,omitempty"`
	ReasoningContent string             `json:"reasoning_content,omitempty"`
	FinalResponse    string             `json:"final_response,omitempty"`

	ToolCalls           []ToolCallState          `json:"tool_calls,omitempty"`
	ToolResults         []ToolResultState        `json:"tool_results,omitempty"`
	Schedule            ToolScheduleState        `json:"schedule,omitempty"`
	PendingPermissions  []PermissionRequestState `json:"pending_permissions,omitempty"`
	ResolvedPermissions []PermissionResultState  `json:"resolved_permissions,omitempty"`

	ResultType  TurnResultType  `json:"result_type,omitempty"`
	Error       *TurnErrorState `json:"error,omitempty"`
	StartedAt   time.Time       `json:"started_at"`
	CompletedAt time.Time       `json:"completed_at,omitempty"`
}

// TurnMachine owns the legal phase transitions of a turn.
type TurnMachine struct {
	state TurnState
}

// NewTurnMachine creates an idle turn.
func NewTurnMachine(sessionID string, turnNumber int, input string, traceID TraceID) *TurnMachine {
	return &TurnMachine{state: TurnState{
		ID:         NewTurnID().S(),
		SessionID:  sessionID,
		TurnNumber: turnNumber,
		Phase:      PhaseIdle,
		TraceID:    traceID.S(),
		Input:      input,
		StartedAt:  time.Now(),
	}}
}

// State returns a copy of the current state.
func (m *TurnMachine) State() TurnState { return m.state }

// Phase returns the current phase.
func (m *TurnMachine) Phase() TurnPhase { return m.state.Phase }

// Start moves idle -> processing input.
func (m *TurnMachine) Start() error {
	if m.state.Phase != PhaseIdle {
		return Errorf(ErrInvalidTurnPhase, "turn %s cannot start from %s", m.state.ID, m.state.Phase)
	}
	m.state.Phase = PhaseProcessingInput
	return nil
}

// StartModelRequest moves to awaiting model response.
func (m *TurnMachine) StartModelRequest(model string, messages, tools int) error {
	if !m.canTransition(PhaseAwaitingModel) {
		return Errorf(ErrInvalidTurnPhase, "turn %s cannot request a model from %s", m.state.ID, m.state.Phase)
	}
	m.state.Phase = PhaseAwaitingModel
	m.state.ModelRequest = &ModelRequestState{Model: model, Messages: messages, Tools: tools}
	return nil
}

// Streaming marks the first streamed token.
func (m *TurnMachine) Streaming() error {
	if m.state.Phase != PhaseAwaitingModel && m.state.Phase != PhaseStreaming {
		return Errorf(ErrInvalidTurnPhase, "turn %s cannot stream from %s", m.state.ID, m.state.Phase)
	}
	m.state.Phase = PhaseStreaming
	return nil
}

// AddStreamingContent appends text to the in-flight response.
func (m *TurnMachine) AddStreamingContent(text string) {
	m.state.StreamingContent += text
}

// AddReasoningContent appends reasoning text.
func (m *TurnMachine) AddReasoningContent(text string) {
	m.state.ReasoningContent += text
}

// SetUsage records model usage for the step.
func (m *TurnMachine) SetUsage(u Usage) {
	if m.state.ModelRequest != nil {
		m.state.ModelRequest.Usage = u
	}
}

// ScheduleTools moves to scheduling and stores the plan.
func (m *TurnMachine) ScheduleTools(calls []ToolCallState, schedule ToolScheduleState) error {
	if !m.canTransition(PhaseSchedulingTools) {
		return Errorf(ErrInvalidTurnPhase, "turn %s cannot schedule tools from %s", m.state.ID, m.state.Phase)
	}
	m.state.Phase = PhaseSchedulingTools
	m.state.ToolCalls = calls
	m.state.Schedule = schedule
	return nil
}

// StartToolExecution moves to executing tools.
func (m *TurnMachine) StartToolExecution() error {
	if m.state.Phase != PhaseSchedulingTools && m.state.Phase != PhaseAwaitingPermission {
		return Errorf(ErrInvalidTurnPhase, "turn %s cannot execute tools from %s", m.state.ID, m.state.Phase)
	}
	m.state.Phase = PhaseExecutingTools
	return nil
}

// StartTool marks one call running.
func (m *TurnMachine) StartTool(id string) {
	for i := range m.state.ToolCalls {
		if m.state.ToolCalls[i].ID == id {
			m.state.ToolCalls[i].Status = ToolRunning
			m.state.ToolCalls[i].StartedAt = time.Now()
		}
	}
}

// CompleteTool records a result.
func (m *TurnMachine) CompleteTool(id string, result ToolResultState) {
	now := time.Now()
	for i := range m.state.ToolCalls {
		if m.state.ToolCalls[i].ID != id {
			continue
		}
		m.state.ToolCalls[i].CompletedAt = now
		m.state.ToolCalls[i].Result = &result
		if result.Success {
			m.state.ToolCalls[i].Status = ToolCompleted
		} else {
			m.state.ToolCalls[i].Status = ToolFailed
		}
	}
	m.state.ToolResults = append(m.state.ToolResults, result)
}

// RequestPermission moves to waiting and records the request.
func (m *TurnMachine) RequestPermission(req PermissionRequestState) error {
	if req.RequestedAt.IsZero() {
		req.RequestedAt = time.Now()
	}
	m.state.Phase = PhaseAwaitingPermission
	m.state.PendingPermissions = append(m.state.PendingPermissions, req)
	for i := range m.state.ToolCalls {
		if m.state.ToolCalls[i].ID == req.ToolCallID {
			m.state.ToolCalls[i].Status = ToolWaitingPermission
		}
	}
	return nil
}

// ResolvePermission removes a pending request and records the answer.
func (m *TurnMachine) ResolvePermission(res PermissionResultState) {
	if res.ResolvedAt.IsZero() {
		res.ResolvedAt = time.Now()
	}
	out := m.state.PendingPermissions[:0]
	for _, p := range m.state.PendingPermissions {
		if p.RequestID != res.RequestID {
			out = append(out, p)
		}
	}
	m.state.PendingPermissions = out
	m.state.ResolvedPermissions = append(m.state.ResolvedPermissions, res)
	if len(m.state.PendingPermissions) == 0 && m.state.Phase == PhaseAwaitingPermission {
		m.state.Phase = PhaseExecutingTools
	}
	if res.Decision == "deny" {
		for i := range m.state.ToolCalls {
			if m.state.ToolCalls[i].ID == res.ToolCallID {
				m.state.ToolCalls[i].Status = ToolPermissionDenied
			}
		}
	}
}

// AggregateResults moves to aggregation.
func (m *TurnMachine) AggregateResults() error {
	if m.state.Phase != PhaseExecutingTools {
		return Errorf(ErrInvalidTurnPhase, "turn %s cannot aggregate from %s", m.state.ID, m.state.Phase)
	}
	m.state.Phase = PhaseAggregatingResults
	return nil
}

// Complete closes a successful turn.
func (m *TurnMachine) Complete(response string, resultType TurnResultType) error {
	if m.state.Phase == PhaseError {
		return Errorf(ErrInvalidTurnPhase, "turn %s is already failed", m.state.ID)
	}
	if resultType == "" {
		resultType = ResultSuccess
	}
	m.state.Phase = PhaseCompleting
	m.state.FinalResponse = response
	m.state.ResultType = resultType
	m.state.CompletedAt = time.Now()
	return nil
}

// Fail closes a failed turn.
func (m *TurnMachine) Fail(err error) {
	m.state.Phase = PhaseError
	m.state.ResultType = ResultExecutionError
	m.state.CompletedAt = time.Now()
	if ce, ok := err.(*CoreError); ok {
		m.state.Error = &TurnErrorState{
			Type: string(ce.Type), Message: ce.Message, Code: ce.Code,
			Recoverable: ce.Recoverable, Retryable: ce.Retryable,
		}
		return
	}
	if err != nil {
		m.state.Error = &TurnErrorState{Type: string(ErrUnknown), Message: err.Error(), Recoverable: true}
	}
}

// IsComplete reports whether the turn reached a terminal phase.
func (m *TurnMachine) IsComplete() bool {
	return m.state.Phase == PhaseCompleting || m.state.Phase == PhaseError
}

// NextPhase returns the phase the loop should enter next.
func (m *TurnMachine) NextPhase() TurnPhase {
	switch m.state.Phase {
	case PhaseIdle:
		return PhaseProcessingInput
	case PhaseProcessingInput:
		return PhaseAwaitingModel
	case PhaseAwaitingModel, PhaseStreaming:
		return PhaseSchedulingTools
	case PhaseSchedulingTools:
		return PhaseExecutingTools
	case PhaseExecutingTools:
		return PhaseAggregatingResults
	case PhaseAggregatingResults:
		return PhaseAwaitingModel
	case PhaseAwaitingPermission:
		return PhaseExecutingTools
	case PhaseCompleting, PhaseError:
		return m.state.Phase
	}
	return PhaseError
}

func (m *TurnMachine) canTransition(next TurnPhase) bool {
	switch m.state.Phase {
	case PhaseIdle:
		return next == PhaseProcessingInput || next == PhaseAwaitingModel
	case PhaseProcessingInput:
		return next == PhaseAwaitingModel
	case PhaseAwaitingModel:
		return next == PhaseStreaming || next == PhaseSchedulingTools || next == PhaseCompleting
	case PhaseStreaming:
		return next == PhaseSchedulingTools || next == PhaseCompleting
	case PhaseSchedulingTools:
		return next == PhaseExecutingTools || next == PhaseAwaitingPermission || next == PhaseCompleting
	case PhaseExecutingTools:
		return next == PhaseAggregatingResults || next == PhaseAwaitingPermission
	case PhaseAwaitingPermission:
		return next == PhaseExecutingTools || next == PhaseAggregatingResults
	case PhaseAggregatingResults:
		return next == PhaseAwaitingModel || next == PhaseCompleting
	case PhaseCompleting, PhaseError:
		return false
	}
	return false
}
