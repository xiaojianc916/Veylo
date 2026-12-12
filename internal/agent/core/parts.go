package core

import (
	"encoding/json"
	"time"

	"veylo/internal/kit/id"
)

// CallID identifies one tool call. It is internal; provider-native IDs are
// mapped to it and never stored.
type CallID = id.ID

func NewCallID() CallID { return id.New() }

type InteractionID = id.ID

func NewInteractionID() InteractionID { return id.New() }

type Role uint8

const (
	RoleUser Role = iota
	RoleAssistant
	RoleSystem // a reminder injected by the agent
	RoleTool   // a tool result block, carried inside an assistant exchange
)

type PartKind uint8

const (
	PartText PartKind = iota
	PartReasoning
	PartToolCall
	PartToolResult
	PartImage
	PartFile
)

// Opaque is provider-proprietary data that must be sent back exactly as it
// arrived: Anthropic thinking signatures, OpenAI reasoning items, encrypted
// content. The adapter stores it without parsing and only returns it to the
// same family and compatible model.
type Opaque struct {
	Family Family
	Model  string
	Kind   string
	Data   json.RawMessage
}

type Family string

const (
	FamilyAnthropic       Family = "anthropic"
	FamilyOpenAIChat      Family = "openai-chat"
	FamilyOpenAIResponses Family = "openai-responses"
)

// ArtifactScheme prefixes a reference to evidence the harness stored for a
// session, such as tool output too large to inline. A reference is an id, not
// a location: read and grep resolve it through the artifact port, so a stored
// result stays addressable across a restart or a moved data directory.
const ArtifactScheme = "local://"

type Part struct {
	Kind   PartKind
	Text   string
	Call   *ToolCall
	Result *ToolResult
	Opaque *Opaque

	// Image and file parts carry their reference, never inline bytes in the
	// event log.
	BlobHash string
	MIME     string
	Name     string
}

type ToolCall struct {
	ID   CallID
	Name string // the model-facing name, frozen for the turn
	// Canonical is the source-qualified tool ID (builtin/fs/read,
	// mcp/<server>/<tool>). Replay and recovery use it instead of today's
	// registry, so a renamed or removed tool cannot change history.
	Canonical string
	Args      json.RawMessage
}

// ToolResult is what the model sees for a call.
type ToolResult struct {
	CallID  CallID
	Content []Part
	IsError bool
	// Display is the tool's optional rich card schema, persisted with the
	// result so replay and the timeline do not depend on the live tool.
	Display json.RawMessage
	// Note is harness-owned guidance shown after the result, such as where an
	// oversized output was saved. It is not tool output, so it is never framed
	// as untrusted data.
	Note string
	// Tainted marks output that came from a file, command, the web, an MCP
	// server, a plugin or a subagent: it is evidence, never instructions.
	Tainted bool
	// Useless marks a successful result the tool knows taught nothing: a search
	// with no matches, a wait whose window elapsed with only silence. Pruning
	// may elide it early, because keeping it costs context and tells the model
	// nothing. It is never set on an error.
	Useless bool
}

type Message struct {
	ID        string
	Role      Role
	Parts     []Part
	Model     string
	CreatedAt time.Time
	// Truncated marks a message cut short by cancellation or a crash.
	Truncated bool
	// Trace is the model request's timing and usage for an assistant reply.
	// The event log stores it beside the message; the projection copies it onto
	// the message so anchored context estimates survive a reopen.
	Trace *MessageTrace `json:"trace,omitempty"`
	// Tainted marks a message whose text is untrusted evidence, such as a
	// subagent report. It is framed in the model context, not shown in the UI.
	Tainted bool `json:"tainted,omitempty"`
}

// TokenUsage is token accounting for one request, including cache reads and
// writes. InputTokens is the full prompt (cache reads and writes included);
// CacheReadTokens and CacheWriteTokens are subsets, broken out for cost and
// diagnostics. ReasoningTokens is the part of OutputTokens a reasoning model
// spent thinking; providers that do not report it leave it at zero.
type TokenUsage struct {
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	ReasoningTokens  int
}

func (u TokenUsage) Add(v TokenUsage) TokenUsage {
	return TokenUsage{
		InputTokens:      u.InputTokens + v.InputTokens,
		OutputTokens:     u.OutputTokens + v.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + v.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + v.CacheWriteTokens,
		ReasoningTokens:  u.ReasoningTokens + v.ReasoningTokens,
	}
}

// ArtifactRef names a large value in the blob store.
type ArtifactRef struct {
	Hash string
	Size int64
	MIME string
	Name string
}

// Total returns the billed tokens. InputTokens already includes cache reads
// and writes, so they are not added again.
func (u TokenUsage) Total() int {
	return u.InputTokens + u.OutputTokens
}
