package core

import (
	"context"
	"encoding/json"
	"time"
)

// InteractionKind is what the agent needs from a human.
type InteractionKind string

const (
	// InteractionApproval approves one or more tool calls. Approvals are
	// batched into one interaction per step.
	InteractionApproval InteractionKind = "approval"
	// InteractionQuestion is ask_user: the user answers a structured question.
	InteractionQuestion InteractionKind = "question"
	// InteractionPlanReview is submit_plan: the user approves a plan.
	InteractionPlanReview InteractionKind = "plan_review"
	// InteractionElicitation is an MCP server asking for input.
	InteractionElicitation InteractionKind = "elicitation"
)

// Interaction is a request for a human decision.
type Interaction struct {
	ID      InteractionID
	Kind    InteractionKind
	Session SessionID
	// Turn relates the request to the turn that waits for it.
	Turn    TurnID
	Payload json.RawMessage
	// Deadline is optional; headless strategies use it to fail fast.
	Deadline time.Time
}

// ApprovalItem is one call inside a batched approval.
type ApprovalItem struct {
	Call CallID
	Name string
	// Title and Preview are what the approval card shows.
	Title   string
	Preview json.RawMessage
	// Effects summarizes the planned side effects.
	Effects string
}

// ApprovalRequest is the payload of InteractionApproval.
type ApprovalRequest struct {
	Items []ApprovalItem
}

// QuestionRequest is the payload of InteractionQuestion: the ask_user tool.
type QuestionRequest struct {
	Question string
	// Options are the suggested answers. An empty list leaves free text to the
	// UI; the agent itself never assumes an answer.
	Options []string
}

// QuestionResponse is the payload of an answer to a question.
type QuestionResponse struct {
	Answer string
}

// PlanReviewRequest is the payload of InteractionPlanReview: the submit_plan
// tool hands its plan to the user before writing anything.
type PlanReviewRequest struct {
	Plan string
}

// PlanReviewResponse is the payload of a plan review answer.
type PlanReviewResponse struct {
	Approved bool
	Feedback string
}

// ElicitationRequest is the payload of InteractionElicitation: an MCP server
// asks for input while one of its tool calls waits. The fields are the common
// subset of an elicitation schema the card can draw.
type ElicitationRequest struct {
	Server  string             `json:"server"`
	Message string             `json:"message"`
	Fields  []ElicitationField `json:"fields,omitempty"`
}

// ElicitationField is one input of an elicitation form.
type ElicitationField struct {
	Name     string   `json:"name"`
	Title    string   `json:"title,omitempty"`
	Hint     string   `json:"hint,omitempty"`
	Kind     string   `json:"kind,omitempty"` // string, number, boolean, enum
	Required bool     `json:"required,omitempty"`
	Options  []string `json:"options,omitempty"`
	Default  string   `json:"default,omitempty"`
}

// ElicitationResponse is the answer to an elicitation. Action is accept,
// decline or cancel; Content carries the accepted field values.
type ElicitationResponse struct {
	Action  string            `json:"action"`
	Content map[string]string `json:"content,omitempty"`
}

// ApprovalDecision is one item's answer.
type ApprovalDecision struct {
	Call CallID
	// Allow is the answer; Remember generates a rule for future calls.
	Allow    bool
	Remember bool
}

// ApprovalResponse is the payload of an approval answer.
type ApprovalResponse struct {
	Decisions []ApprovalDecision
	// StopAfter denies the rest of the batch and ends the turn after this
	// step.
	StopAfter bool
}

// Response is the answer to any interaction.
type Response struct {
	// Answered is false when the user refused or the request expired.
	Answered bool
	Data     json.RawMessage
}

// Interactor asks a human. Implementations block until the user answers, the
// context is cancelled, or the deadline passes.
//
// The UI implements it by posting a card and waiting; automation uses a
// headless policy that denies, or hangs and notifies. The agent never knows
// which one it has.
type Interactor interface {
	Request(ctx context.Context, in Interaction) (Response, error)
}

// HeadlessInteractor denies everything, for automation and tests that must not
// block on a human.
type HeadlessInteractor struct{}

// Request implements Interactor.
func (HeadlessInteractor) Request(ctx context.Context, in Interaction) (Response, error) {
	return Response{Answered: false}, nil
}
