package core

import (
	"encoding/json"
	"time"

	"poietica/internal/kit/id"
)

// CallID identifies one tool call. It is internal; provider-native IDs are
// mapped to it and never stored.
type CallID = id.ID

// NewCallID returns a fresh call identifier.
func NewCallID() CallID { return id.New() }

// InteractionID identifies one pending human interaction.
type InteractionID = id.ID

// NewInteractionID returns a fresh interaction identifier.
func NewInteractionID() InteractionID { return id.New() }

// Role is who produced a message.
type Role uint8

const (
	RoleUser Role = iota
	RoleAssistant
	RoleSystem // a reminder injected by the agent
	RoleTool   // a tool result block, carried inside an assistant exchange
)

// PartKind is the kind of one message part.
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

// Family names a provider protocol family.
type Family string

const (
	FamilyAnthropic       Family = "anthropic"
	FamilyOpenAIChat      Family = "openai-chat"
	FamilyOpenAIResponses Family = "openai-responses"
)

// Part is one piece of a message.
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

// ToolCall is a model's request to run a tool.
type ToolCall struct {
	ID   CallID
	Name string // the model-facing name, frozen for the turn
	Args json.RawMessage
}

// ToolResult is what the model sees for a call.
type ToolResult struct {
	CallID  CallID
	Content []Part
	IsError bool
}

// Message is one stored message.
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
// writes. It is separate from Usage, the older two-counter type the legacy
// turn bookkeeping still uses.
type TokenUsage struct {
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
}

// Add returns u plus v.
func (u TokenUsage) Add(v TokenUsage) TokenUsage {
	return TokenUsage{
		InputTokens:      u.InputTokens + v.InputTokens,
		OutputTokens:     u.OutputTokens + v.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens + v.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + v.CacheWriteTokens,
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
