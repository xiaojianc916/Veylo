package core

import (
	"encoding/json"
	"time"
)

// SessionEventType names one entry in a session log. Names are past-tense
// facts in dotted form and are persisted verbatim.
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

	// TypeToolsActivated records tools a tool_search call made callable, so the
	// discovery is auditable and a future rewind can undo it.
	TypeToolsActivated SessionEventType = "tools.activated"

	TypeChangeRecorded SessionEventType = "change.recorded"
	TypeChangeRestored SessionEventType = "change.restored"

	TypeSubagentSpawned  SessionEventType = "subagent.spawned"
	TypeSubagentFinished SessionEventType = "subagent.finished"
	// TypeSubagentReport carries a background child's final report into the
	// parent session. The report is untrusted evidence, not user text.
	TypeSubagentReport SessionEventType = "subagent.report"

	TypeRecoveryApplied SessionEventType = "recovery.applied"

	// TypeBranchSummary is attached at the navigation target: the abandoned
	// branch's account of what it tried, so the branch that continues does not
	// repeat it.
	TypeBranchSummary SessionEventType = "branch.summary"

	// TypeBranchMoved moves the session's leaf without rewriting history: the
	// abandoned branch stays in the log, and everything appended afterwards
	// continues from the target. The payload names both ends, so a reader can
	// draw the tree without replaying it.
	TypeBranchMoved SessionEventType = "branch.moved"

	// TypeModelUsage records a model call that is not part of the conversation:
	// compaction, title generation, a side request. It carries usage and cost
	// without adding a message or a turn, so the usage page can bill them
	// without the transcript pretending a turn happened.
	TypeModelUsage SessionEventType = "model.usage"
)

// SessionEvent is one persistent entry. Sequence is assigned by the session
// actor and is strictly increasing within the session, which is also the order
// a reader replays it in.
//
// Parent is the entry this one continues from. Zero means "the entry before it
// in the log": that single rule is what makes a session written before branches
// existed read as one chain, and it is why the first entry is the root. A new
// entry inherits the session's current leaf, so branching is just a different
// parent — history is never rewritten.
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

// Chain numbers events from one and links each to the one before it. A fork and
// a test fixture both need a linear journal; live appends get the same shape
// from the actor, which reserves the numbers itself.
func Chain(events []SessionEvent) []SessionEvent {
	out := make([]SessionEvent, len(events))
	for i, e := range events {
		e.Seq = uint64(i + 1)
		e.Parent = uint64(i)
		out[i] = e
	}
	return out
}

// DecodeEventPayload decodes a payload into T; an empty payload yields the
// zero value.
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

// ModelSetData records a model switch at a turn boundary.
type ModelSetData struct {
	Profile string `json:"profile"`
	Model   string `json:"model"`
	Family  string `json:"family,omitempty"`
}

type ModeSetData struct {
	Mode string `json:"mode"`
}

// TurnStartedData records the frozen tool set digest.
type TurnStartedData struct {
	Toolset string `json:"toolset"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	// Tools is the model-name to canonical-ID mapping, recorded only when the
	// digest changes. History then replays without today's registry.
	Tools map[string]string `json:"tools,omitempty"`
}

type TurnEndedData struct {
	Status string     `json:"status"`
	Reason string     `json:"reason,omitempty"`
	Code   string     `json:"code,omitempty"`
	Usage  TokenUsage `json:"usage,omitempty"`
	Model  string     `json:"model,omitempty"`
}

// MessageTrace records what one model request spent and when it happened.
// It is nil when the request recorded nothing worth keeping.
type MessageTrace struct {
	StartedAt    time.Time  `json:"started_at,omitempty"`
	FirstTokenAt time.Time  `json:"first_token_at,omitempty"`
	CompletedAt  time.Time  `json:"completed_at,omitempty"`
	Usage        TokenUsage `json:"usage,omitempty"`
	// UsageReported distinguishes a provider that reported zero tokens from
	// one that reported nothing at all.
	UsageReported bool `json:"usage_reported,omitempty"`
}

// MessageData records a complete message. Streaming never appears here;
// only the final message is durable.
type MessageData struct {
	Message Message       `json:"message"`
	Trace   *MessageTrace `json:"trace,omitempty"`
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

type ToolFinishedData struct {
	Call     CallID       `json:"call"`
	Name     string       `json:"name"`
	Status   string       `json:"status"` // ok | error | denied | cancelled | interrupted
	Executed ExecutedFlag `json:"executed"`
	Result   *MessageData `json:"result,omitempty"`
	// Display is the optional UI schema a tool returns for a rich card. It is
	// data, never executed, and the timeline renders it through a registered
	// renderer.
	Display json.RawMessage `json:"display,omitempty"`
	// Note is harness guidance that follows the result in the model context,
	// kept separate so it is not framed as tool output.
	Note string `json:"note,omitempty"`
	// Tainted marks a result whose content is untrusted evidence.
	Tainted bool `json:"tainted,omitempty"`
	// Useless marks a successful result that taught nothing, so pruning may
	// elide it before the recent window ends.
	Useless bool `json:"useless,omitempty"`
}

// ExecutedFlag says whether a call could have had a side effect.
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
	By     string          `json:"by"` // user | policy | expired
	Answer json.RawMessage `json:"answer,omitempty"`
}

// CompactCarry is what a compaction preserves beside its prose summary: the
// user's own messages (verbatim, so constraints survive) and the files the
// agent read or changed (so a later step knows what it already touched).
type CompactCarry struct {
	UserMessages  []string `json:"user_messages,omitempty"`
	FilesRead     []string `json:"files_read,omitempty"`
	FilesModified []string `json:"files_modified,omitempty"`
}

// MergeOrdered appends the entries of next that are not already in list,
// preserving list's order and capping the result at max.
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
	UptoSeq uint64 `json:"upto_seq"`
	Summary string `json:"summary"`
	// Carry is what the summary keeps verbatim; it merges with the previous
	// boundary's carry across repeated compactions.
	Carry CompactCarry `json:"carry,omitempty"`
	// ReplacedTokens is the estimated input size the boundary replaced.
	ReplacedTokens int `json:"replaced_tokens,omitempty"`
	// Mode is "cached" or "condensed": how the summary was requested.
	Mode string `json:"mode,omitempty"`
	// TokensAfter is the estimated size of the context the boundary left, so a
	// reader can tell whether a compaction actually made headroom.
	TokensAfter int `json:"tokens_after,omitempty"`
}

// BranchSummaryData is the summary written when a leaf move abandons a branch.
// From and To are the leaves on either side of the move.
type BranchSummaryData struct {
	From    uint64 `json:"from"`
	To      uint64 `json:"to"`
	Summary string `json:"summary"`
}

// BranchMovedData is a leaf move: the session stops continuing from From and
// continues from To. From is recorded for the tree view and for diagnostics; it
// is not an ancestor of To.
type BranchMovedData struct {
	From   uint64 `json:"from"`
	To     uint64 `json:"to"`
	Reason string `json:"reason,omitempty"`
}

// ModelUsageData is one side call's cost. Purpose names what the call was for
// ("compaction:cached", "title"), so a reader can group it without a turn or a
// transcript message. Error is set when the call failed after being billed.
type ModelUsageData struct {
	Purpose    string     `json:"purpose"`
	Model      string     `json:"model,omitempty"`
	Usage      TokenUsage `json:"usage,omitempty"`
	StopReason string     `json:"stop_reason,omitempty"`
	DurationMs int64      `json:"duration_ms,omitempty"`
	Error      string     `json:"error,omitempty"`
}

type CompactMicroData struct {
	Calls int `json:"calls"`
	// Superseded and Useless are the subsets blanked because a later read
	// replaced them or the tool marked them empty; both cost no model call.
	Superseded  int `json:"superseded,omitempty"`
	Useless     int `json:"useless,omitempty"`
	SavedTokens int `json:"saved_tokens,omitempty"`
}

// ToolsActivatedData names the canonical tools a search made available.
type ToolsActivatedData struct {
	Names []string `json:"names"`
}

// ChangeRecordedData records a rollback checkpoint.
type ChangeRecordedData struct {
	Turn  TurnID   `json:"turn"`
	Level int      `json:"level"` // 1 exact, 2 snapshot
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

type SubagentFinishedData struct {
	Child  SessionID `json:"child"`
	Status string    `json:"status"`
}

// SubagentReportData is a background child's report, delivered as an event at
// the parent's next step boundary (or shown on its own when the parent is
// idle).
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
