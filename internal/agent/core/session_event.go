package core

import (
	"encoding/json"
	"time"
)

// SessionEventType names one entry in a session log. The vocabulary is the v2
// one: past-tense facts, dotted names. It coexists with the older EventType
// vocabulary while the runtime is migrated; new code uses these names and
// persistence stores them verbatim.
type SessionEventType string

const (
	// Session lifecycle.
	TypeSessionCreated SessionEventType = "session.created"
	TypeSessionForked  SessionEventType = "session.forked"
	TypeSessionModel   SessionEventType = "session.model_set"
	TypeSessionMode    SessionEventType = "session.mode_set"

	// Turns.
	TypeTurnStarted SessionEventType = "turn.started"
	TypeTurnEnded   SessionEventType = "turn.ended"

	// Messages.
	TypeMessageUser      SessionEventType = "message.user"
	TypeMessageAssistant SessionEventType = "message.assistant"
	TypeMessageReminder  SessionEventType = "message.reminder"

	// Tools.
	TypeToolDecided  SessionEventType = "tool.decided"
	TypeToolStarted  SessionEventType = "tool.started"
	TypeToolFinished SessionEventType = "tool.finished"

	// Interactions.
	TypeInteractionRequested SessionEventType = "interaction.requested"
	TypeInteractionResolved  SessionEventType = "interaction.resolved"

	// Context.
	TypeCompactBoundary SessionEventType = "compact.boundary"
	TypeCompactMicro    SessionEventType = "compact.micro"

	// Changes.
	TypeChangeRecorded SessionEventType = "change.recorded"
	TypeChangeRestored SessionEventType = "change.restored"

	// Subagents.
	TypeSubagentSpawned  SessionEventType = "subagent.spawned"
	TypeSubagentFinished SessionEventType = "subagent.finished"

	// Recovery.
	TypeRecoveryApplied SessionEventType = "recovery.applied"
)

// SessionEvent is one persistent entry. Sequence is assigned by the session
// actor and is strictly increasing within the session; an event's type
// carries its own payload version so older entries stay readable.
type SessionEvent struct {
	Session SessionID        `json:"session"`
	Seq     uint64           `json:"seq"`
	Type    SessionEventType `json:"type"`
	// V is the payload version of this event type.
	V       uint16          `json:"v"`
	Turn    TurnID          `json:"turn,omitempty"`
	Step    int             `json:"step,omitempty"`
	At      time.Time       `json:"at"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// DecodeEventPayload decodes a payload into T.
func DecodeEventPayload[T any](e SessionEvent) (T, error) {
	var v T
	if len(e.Payload) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(e.Payload, &v); err != nil {
		return v, err
	}
	return v, nil
}

// Payload shapes of the persistent events.

// SessionCreatedData records how a session began.
type SessionCreatedData struct {
	Thread    string `json:"thread,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Origin    string `json:"origin,omitempty"`
}

// SessionForkedData records a fork.
type SessionForkedData struct {
	From  SessionID `json:"from"`
	AtSeq uint64    `json:"at_seq"`
}

// ModelSetData records a model switch at a turn boundary.
type ModelSetData struct {
	Profile string `json:"profile"`
	Model   string `json:"model"`
	Family  string `json:"family,omitempty"`
}

// ModeSetData records a permission mode switch.
type ModeSetData struct {
	Mode string `json:"mode"`
}

// TurnStartedData records the frozen tool set digest.
type TurnStartedData struct {
	Toolset string `json:"toolset"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
}

// TurnEndedData records the outcome.
type TurnEndedData struct {
	Status string     `json:"status"`
	Reason string     `json:"reason,omitempty"`
	Usage  TokenUsage `json:"usage,omitempty"`
	Model  string     `json:"model,omitempty"`
}

// MessageData records a complete message. Streaming never appears here;
// only the final message is durable.
type MessageData struct {
	Message Message `json:"message"`
}

// ToolDecidedData records the policy decision and where it came from.
type ToolDecidedData struct {
	Call     CallID `json:"call"`
	Name     string `json:"name"`
	Mode     string `json:"mode"`
	Decision string `json:"decision"`
	Source   string `json:"source,omitempty"`
	Rule     string `json:"rule,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// ToolStartedData records that execution is about to begin. It is written
// synchronously before the side effect, which makes recovery decidable.
type ToolStartedData struct {
	Call CallID `json:"call"`
	Name string `json:"name"`
}

// ToolFinishedData records a settled call.
type ToolFinishedData struct {
	Call     CallID       `json:"call"`
	Name     string       `json:"name"`
	Status   string       `json:"status"` // ok | error | denied | cancelled | interrupted
	Executed ExecutedFlag `json:"executed"`
	Result   *MessageData `json:"result,omitempty"`
}

// ExecutedFlag says whether a call could have had a side effect.
type ExecutedFlag string

const (
	ExecutedNo      ExecutedFlag = "false"
	ExecutedYes     ExecutedFlag = "true"
	ExecutedUnknown ExecutedFlag = "unknown"
)

// InteractionRequestedData records a pending interaction.
type InteractionRequestedData struct {
	Interaction Interaction `json:"interaction"`
}

// InteractionResolvedData records how it ended.
type InteractionResolvedData struct {
	ID     InteractionID   `json:"id"`
	By     string          `json:"by"` // user | policy | expired
	Answer json.RawMessage `json:"answer,omitempty"`
}

// CompactBoundaryData records a summary boundary.
type CompactBoundaryData struct {
	UptoSeq uint64 `json:"upto_seq"`
	Summary string `json:"summary"`
}

// CompactMicroData records a microcompaction pass.
type CompactMicroData struct {
	Calls int `json:"calls"`
}

// ChangeRecordedData records a rollback checkpoint.
type ChangeRecordedData struct {
	Turn  TurnID   `json:"turn"`
	Level int      `json:"level"` // 1 exact, 2 snapshot
	Refs  []string `json:"refs,omitempty"`
}

// ChangeRestoredData records a rollback.
type ChangeRestoredData struct {
	Turn TurnID `json:"turn"`
}

// SubagentData records a child session.
type SubagentData struct {
	Call    CallID    `json:"call"`
	Session SessionID `json:"session"`
	Status  string    `json:"status,omitempty"`
}

// SubagentSpawnedData records a child session the task tool started. The
// parent log keeps it so startup recovery can find interrupted children.
type SubagentSpawnedData struct {
	Child      SessionID `json:"child"`
	Call       CallID    `json:"call,omitempty"`
	Agent      string    `json:"agent,omitempty"`
	Workspace  string    `json:"workspace,omitempty"`
	Mode       string    `json:"mode,omitempty"`
	MaxSteps   int       `json:"max_steps,omitempty"`
	Background bool      `json:"background,omitempty"`
}

// SubagentFinishedData records how a child session ended.
type SubagentFinishedData struct {
	Child  SessionID `json:"child"`
	Status string    `json:"status"`
}

// RecoveryAppliedData lists the repairs a recovery pass performed.
type RecoveryAppliedData struct {
	Repairs []string `json:"repairs"`
}

// SurfaceEvent is one transient broadcast item: a token delta, a progress
// notice, a retry countdown. It is never written to the log.
type SurfaceEvent struct {
	Session SessionID
	Step    int
	Kind    string
	Text    string
	Call    CallID
	At      time.Time
}
