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
}

type Message struct {
	ID        string
	Role      Role
	Parts     []Part
	Model     string
	CreatedAt time.Time
	// Truncated marks a message cut short by cancellation or a crash.
	Truncated bool
}

// TokenUsage is token accounting for one request, including cache reads and
// writes. ReasoningTokens is the part of OutputTokens a reasoning model spent
// thinking; providers that do not report it leave it at zero.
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

// Total returns the number of billed tokens.
func (u TokenUsage) Total() int {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}
