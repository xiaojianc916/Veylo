package core

import (
	"context"
	"encoding/json"
	"time"
)

type InteractionKind string

const (
	InteractionApproval    InteractionKind = "approval"
	InteractionQuestion    InteractionKind = "question"
	InteractionPlanReview  InteractionKind = "plan_review"
	InteractionElicitation InteractionKind = "elicitation"
)

type Interaction struct {
	ID       InteractionID
	Kind     InteractionKind
	Session  SessionID
	Turn     TurnID
	Payload  json.RawMessage
	Deadline time.Time
	Expired  bool
}

type ApprovalItem struct {
	Call    CallID
	Name    string
	Title   string
	Preview json.RawMessage
	Effects string
}

type ApprovalRequest struct {
	Items []ApprovalItem
}

type QuestionRequest struct {
	Question string
	Options  []string
}

type QuestionResponse struct {
	Answer string
}

type PlanReviewRequest struct {
	Plan string
}

type PlanReviewResponse struct {
	Approved bool
	Feedback string
}

type ElicitationRequest struct {
	Server  string             `json:"server"`
	Message string             `json:"message"`
	Fields  []ElicitationField `json:"fields,omitempty"`
}

type ElicitationField struct {
	Name     string   `json:"name"`
	Title    string   `json:"title,omitempty"`
	Hint     string   `json:"hint,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Required bool     `json:"required,omitempty"`
	Options  []string `json:"options,omitempty"`
	Default  string   `json:"default,omitempty"`
}

type ElicitationResponse struct {
	Action  string            `json:"action"`
	Content map[string]string `json:"content,omitempty"`
}

type ApprovalDecision struct {
	Call     CallID
	Allow    bool
	Remember bool
}

type ApprovalResponse struct {
	Decisions []ApprovalDecision
	StopAfter bool
}

type Response struct {
	Answered bool
	Data     json.RawMessage
}

type Interactor interface {
	Request(ctx context.Context, in Interaction) (Response, error)
}

type HeadlessInteractor struct{}

func (HeadlessInteractor) Request(ctx context.Context, in Interaction) (Response, error) {
	return Response{Answered: false}, nil
}
