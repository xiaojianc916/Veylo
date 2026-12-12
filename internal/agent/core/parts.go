package core

import (
	"encoding/json"
	"time"

	"veylo/internal/kit/id"
)

type CallID = id.ID

func NewCallID() CallID { return id.New() }

type InteractionID = id.ID

func NewInteractionID() InteractionID { return id.New() }

type Role uint8

const (
	RoleUser Role = iota
	RoleAssistant
	RoleSystem
	RoleTool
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

const ArtifactScheme = "local://"

type Part struct {
	Kind   PartKind
	Text   string
	Call   *ToolCall
	Result *ToolResult
	Opaque *Opaque

	BlobHash string
	MIME     string
	Name     string
}

type ToolCall struct {
	ID        CallID
	Name      string
	Canonical string
	Args      json.RawMessage
}

type ToolResult struct {
	CallID  CallID
	Content []Part
	IsError bool
	Display json.RawMessage
	Note    string
	Tainted bool
	Useless bool
}

type Message struct {
	ID        string
	Role      Role
	Parts     []Part
	Model     string
	CreatedAt time.Time
	Truncated bool
	Trace     *MessageTrace `json:"trace,omitempty"`
	Tainted   bool          `json:"tainted,omitempty"`
}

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

type ArtifactRef struct {
	Hash string
	Size int64
	MIME string
	Name string
}

func (u TokenUsage) Total() int {
	return u.InputTokens + u.OutputTokens
}
