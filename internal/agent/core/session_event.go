package core

import (
	"encoding/json"
	"time"
)

type SessionEventType string

const (
	TypeSessionCreated SessionEventType = "session.created"
	TypeSessionForked  SessionEventType = "session.forked"
	TypeSessionModel   SessionEventType = "session.model_set"
	TypeSessionMode    SessionEventType = "session.mode_set"

	TypeTurnStarted SessionEventType = "turn.started"
	TypeTurnEnded   SessionEventType = "turn.ended"

	TypeMessageUser      SessionEventType = "message.user"
	TypeMessageAssistant SessionEventType = "message.assistant"
	TypeMessageReminder  SessionEventType = "message.reminder"

	TypeToolDecided  SessionEventType = "tool.decided"
	TypeToolStarted  SessionEventType = "tool.started"
	TypeToolFinished SessionEventType = "tool.finished"

	TypeInteractionRequested SessionEventType = "interaction.requested"
	TypeInteractionResolved  SessionEventType = "interaction.resolved"

	TypeCompactBoundary SessionEventType = "compact.boundary"
	TypeCompactMicro    SessionEventType = "compact.micro"

	TypeToolsActivated SessionEventType = "tools.activated"

	TypeChangeRecorded SessionEventType = "change.recorded"
	TypeChangeRestored SessionEventType = "change.restored"

	TypeSubagentSpawned  SessionEventType = "subagent.spawned"
	TypeSubagentFinished SessionEventType = "subagent.finished"
	TypeSubagentReport   SessionEventType = "subagent.report"

	TypeRecoveryApplied SessionEventType = "recovery.applied"

	TypeBranchSummary SessionEventType = "branch.summary"

	TypeBranchMoved SessionEventType = "branch.moved"

	TypeModelUsage SessionEventType = "model.usage"
)

// Zero Parent means "the entry before it in the log": that single rule keeps a
// session written before branches existed readable as one chain. A new entry
// inherits the session's leaf, so branching never rewrites history.
type SessionEvent struct {
	Session SessionID        `json:"session"`
	Seq     uint64           `json:"seq"`
	Parent  uint64           `json:"parent,omitempty"`
	Type    SessionEventType `json:"type"`
	Turn    TurnID           `json:"turn,omitempty"`
	Step    int              `json:"step,omitempty"`
	At      time.Time        `json:"at"`
	Payload json.RawMessage  `json:"payload,omitempty"`
}

func Chain(events []SessionEvent) []SessionEvent {
	out := make([]SessionEvent, len(events))
	for i, e := range events {
		e.Seq = uint64(i + 1)
		e.Parent = uint64(i)
		out[i] = e
	}
	return out
}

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

type SessionCreatedData struct {
	Thread    string `json:"thread,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Origin    string `json:"origin,omitempty"`
}

type SessionForkedData struct {
	From  SessionID `json:"from"`
	AtSeq uint64    `json:"at_seq"`
}

type ModelSetData struct {
	Profile string `json:"profile"`
	Model   string `json:"model"`
	Family  string `json:"family,omitempty"`
}

type ModeSetData struct {
	Mode string `json:"mode"`
}

type TurnStartedData struct {
	Toolset string            `json:"toolset"`
	Model   string            `json:"model,omitempty"`
	Mode    string            `json:"mode,omitempty"`
	Tools   map[string]string `json:"tools,omitempty"`
}

type TurnEndedData struct {
	Status string     `json:"status"`
	Reason string     `json:"reason,omitempty"`
	Code   string     `json:"code,omitempty"`
	Usage  TokenUsage `json:"usage,omitempty"`
	Model  string     `json:"model,omitempty"`
}

type MessageTrace struct {
	StartedAt     time.Time  `json:"started_at,omitempty"`
	FirstTokenAt  time.Time  `json:"first_token_at,omitempty"`
	CompletedAt   time.Time  `json:"completed_at,omitempty"`
	Usage         TokenUsage `json:"usage,omitempty"`
	UsageReported bool       `json:"usage_reported,omitempty"`
}

type MessageData struct {
	Message Message       `json:"message"`
	Trace   *MessageTrace `json:"trace,omitempty"`
}

type ToolDecidedData struct {
	Call     CallID `json:"call"`
	Name     string `json:"name"`
	Mode     string `json:"mode"`
	Decision string `json:"decision"`
	Source   string `json:"source,omitempty"`
	Rule     string `json:"rule,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type ToolStartedData struct {
	Call CallID `json:"call"`
	Name string `json:"name"`
}

type ToolFinishedData struct {
	Call     CallID          `json:"call"`
	Name     string          `json:"name"`
	Status   string          `json:"status"`
	Executed ExecutedFlag    `json:"executed"`
	Result   *MessageData    `json:"result,omitempty"`
	Display  json.RawMessage `json:"display,omitempty"`
	Note     string          `json:"note,omitempty"`
	Tainted  bool            `json:"tainted,omitempty"`
	Useless  bool            `json:"useless,omitempty"`
}

type ExecutedFlag string

const (
	ExecutedNo      ExecutedFlag = "false"
	ExecutedYes     ExecutedFlag = "true"
	ExecutedUnknown ExecutedFlag = "unknown"
)

type InteractionRequestedData struct {
	Interaction Interaction `json:"interaction"`
}

type InteractionResolvedData struct {
	ID     InteractionID   `json:"id"`
	By     string          `json:"by"`
	Answer json.RawMessage `json:"answer,omitempty"`
}

type CompactCarry struct {
	UserMessages  []string `json:"user_messages,omitempty"`
	FilesRead     []string `json:"files_read,omitempty"`
	FilesModified []string `json:"files_modified,omitempty"`
}

func (c CompactCarry) MergeOrdered(next CompactCarry, maxUsers, maxFiles int) CompactCarry {
	merge := func(dst, src []string, max int) []string {
		seen := make(map[string]bool, len(dst)+len(src))
		out := make([]string, 0, len(dst)+len(src))
		for _, s := range append(append([]string(nil), dst...), src...) {
			if s == "" || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
		if max > 0 && len(out) > max {
			out = out[len(out)-max:]
		}
		return out
	}
	return CompactCarry{
		UserMessages:  merge(c.UserMessages, next.UserMessages, maxUsers),
		FilesRead:     merge(c.FilesRead, next.FilesRead, maxFiles),
		FilesModified: merge(c.FilesModified, next.FilesModified, maxFiles),
	}
}

type CompactBoundaryData struct {
	UptoSeq        uint64       `json:"upto_seq"`
	Summary        string       `json:"summary"`
	Carry          CompactCarry `json:"carry,omitempty"`
	ReplacedTokens int          `json:"replaced_tokens,omitempty"`
	Mode           string       `json:"mode,omitempty"`
	TokensAfter    int          `json:"tokens_after,omitempty"`
}

type BranchSummaryData struct {
	From    uint64 `json:"from"`
	To      uint64 `json:"to"`
	Summary string `json:"summary"`
}

type BranchMovedData struct {
	From   uint64 `json:"from"`
	To     uint64 `json:"to"`
	Reason string `json:"reason,omitempty"`
}

type ModelUsageData struct {
	Purpose    string     `json:"purpose"`
	Model      string     `json:"model,omitempty"`
	Usage      TokenUsage `json:"usage,omitempty"`
	StopReason string     `json:"stop_reason,omitempty"`
	DurationMs int64      `json:"duration_ms,omitempty"`
	Error      string     `json:"error,omitempty"`
}

type CompactMicroData struct {
	Calls       int `json:"calls"`
	Superseded  int `json:"superseded,omitempty"`
	Useless     int `json:"useless,omitempty"`
	SavedTokens int `json:"saved_tokens,omitempty"`
}

type ToolsActivatedData struct {
	Names []string `json:"names"`
}

type ChangeRecordedData struct {
	Turn  TurnID   `json:"turn"`
	Level int      `json:"level"`
	Refs  []string `json:"refs,omitempty"`
}

type ChangeRestoredData struct {
	Turn TurnID `json:"turn"`
}

type SubagentData struct {
	Call    CallID    `json:"call"`
	Session SessionID `json:"session"`
	Status  string    `json:"status,omitempty"`
}

type SubagentSpawnedData struct {
	Child      SessionID `json:"child"`
	Call       CallID    `json:"call,omitempty"`
	Agent      string    `json:"agent,omitempty"`
	Workspace  string    `json:"workspace,omitempty"`
	Mode       string    `json:"mode,omitempty"`
	MaxSteps   int       `json:"max_steps,omitempty"`
	Background bool      `json:"background,omitempty"`
}

type SubagentFinishedData struct {
	Child  SessionID `json:"child"`
	Status string    `json:"status"`
}

type SubagentReportData struct {
	Child  SessionID  `json:"child"`
	Agent  string     `json:"agent,omitempty"`
	Status string     `json:"status,omitempty"`
	Report string     `json:"report"`
	Footer string     `json:"footer,omitempty"`
	Usage  TokenUsage `json:"usage,omitempty"`
}

type RecoveryAppliedData struct {
	Repairs []string `json:"repairs"`
}
