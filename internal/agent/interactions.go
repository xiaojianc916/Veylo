package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"poietica/internal/domain"
	"poietica/internal/tools"
)

// planTool and askTool are the two interactive tools. They suspend the turn
// until the composer's plan/question panel answers, exactly as a permission
// prompt suspends a tool call. Their timeout is long: a person may take a
// while, and cancellation still comes from the run context.
func (e *Engine) planTool() tools.Tool {
	return tools.Tool{
		Name: "submit_plan",
		Description: "Present a concrete implementation plan and wait for the user to approve, revise or reject it. " +
			"Use it when the task needs a decision before editing files.",
		Safety:     domain.SafetyRead,
		ReadOnly:   true,
		SideEffect: "none",
		Permission: "interaction",
		Risk:       "low",
		Timeout:    24 * time.Hour,
		Parameters: tools.ParamSchema(map[string]any{
			"title":    tools.Prop("string", "A one-line title for the plan."),
			"markdown": tools.Prop("string", "The plan as Markdown, with concrete steps and affected files."),
			"path":     tools.Prop("string", "Optional path of a plan file to show beside the title."),
		}, "title", "markdown"),
		Run: func(ctx context.Context, raw json.RawMessage, env tools.Env) (string, error) {
			var args struct {
				Title    string `json:"title"`
				Markdown string `json:"markdown"`
				Path     string `json:"path"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			return e.awaitPlan(ctx, env, PlanRequest{
				Title:    strings.TrimSpace(args.Title),
				Markdown: args.Markdown,
				Path:     strings.TrimSpace(args.Path),
			})
		},
	}
}

func (e *Engine) askTool() tools.Tool {
	return tools.Tool{
		Name: "ask_user",
		Description: "Ask the user one or more structured questions and wait for the answers. " +
			"Use it when a decision cannot be inferred from the workspace.",
		Safety:     domain.SafetyRead,
		ReadOnly:   true,
		SideEffect: "none",
		Permission: "interaction",
		Risk:       "low",
		Timeout:    24 * time.Hour,
		Parameters: json.RawMessage(`{
			"type":"object",
			"properties":{
				"header":{"type":"string","description":"Short label above the question group."},
				"questions":{"type":"array","items":{
					"type":"object",
					"properties":{
						"id":{"type":"string"},
						"header":{"type":"string"},
						"question":{"type":"string"},
						"body":{"type":"string"},
						"options":{"type":"array","items":{
							"type":"object",
							"properties":{
								"id":{"type":"string"},
								"label":{"type":"string"},
								"description":{"type":"string"}
							},
							"required":["id","label"]
						}},
						"multiSelect":{"type":"boolean"},
						"allowOther":{"type":"boolean"},
						"otherLabel":{"type":"string"}
					},
					"required":["id","question"]
				}}
			},
			"required":["questions"]
		}`),
		Run: func(ctx context.Context, raw json.RawMessage, env tools.Env) (string, error) {
			var args struct {
				Header    string         `json:"header"`
				Questions []QuestionItem `json:"questions"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return "", err
			}
			if len(args.Questions) == 0 {
				return "", errors.New("questions is required")
			}
			return e.awaitQuestions(ctx, env, QuestionRequest{
				Header:    strings.TrimSpace(args.Header),
				Questions: args.Questions,
			})
		},
	}
}

func (e *Engine) awaitPlan(ctx context.Context, env tools.Env, request PlanRequest) (string, error) {
	e.mu.Lock()
	lr := e.runs[env.ThreadID]
	if lr == nil {
		e.mu.Unlock()
		return "", ErrNoRun
	}
	if lr.plan != nil {
		e.mu.Unlock()
		return "", errors.New("a plan is already waiting for an answer")
	}
	if request.Title == "" {
		request.Title = "计划"
	}
	request.ID = domain.NewID("pl")
	ch := make(chan PlanResolution, 1)
	lr.plan = &request
	lr.planCh = ch
	lr.status = domain.RunWaitingApproval
	e.mu.Unlock()
	e.notify(env.ThreadID)

	var resolution PlanResolution
	select {
	case <-ctx.Done():
		e.mu.Lock()
		if lr.plan != nil && lr.plan.ID == request.ID {
			lr.plan = nil
			lr.planCh = nil
			lr.status = domain.RunRunning
		}
		e.mu.Unlock()
		e.notify(env.ThreadID)
		return "", ctx.Err()
	case resolution = <-ch:
	}

	payload, _ := json.Marshal(map[string]string{
		"decision": resolution.Decision,
		"feedback": resolution.Feedback,
	})
	return string(payload), nil
}

func (e *Engine) awaitQuestions(ctx context.Context, env tools.Env, request QuestionRequest) (string, error) {
	e.mu.Lock()
	lr := e.runs[env.ThreadID]
	if lr == nil {
		e.mu.Unlock()
		return "", ErrNoRun
	}
	if lr.question != nil {
		e.mu.Unlock()
		return "", errors.New("a question is already waiting for an answer")
	}
	request.ID = domain.NewID("qs")
	ch := make(chan QuestionResponse, 1)
	lr.question = &request
	lr.questionCh = ch
	lr.status = domain.RunWaitingApproval
	e.mu.Unlock()
	e.notify(env.ThreadID)

	var response QuestionResponse
	select {
	case <-ctx.Done():
		e.mu.Lock()
		if lr.question != nil && lr.question.ID == request.ID {
			lr.question = nil
			lr.questionCh = nil
			lr.status = domain.RunRunning
		}
		e.mu.Unlock()
		e.notify(env.ThreadID)
		return "", ctx.Err()
	case response = <-ch:
	}

	payload, _ := json.Marshal(response)
	return string(payload), nil
}

// ResolvePlan answers a waiting plan. Approving a plan leaves plan mode so
// the following tool calls may edit the workspace.
func (e *Engine) ResolvePlan(id, decision, feedback string) error {
	if decision != "approve" && decision != "revise" && decision != "reject" {
		return fmt.Errorf("unknown plan decision %q", decision)
	}
	e.mu.Lock()
	var lr *liveRun
	for _, run := range e.runs {
		if run.plan != nil && run.plan.ID == id {
			lr = run
			break
		}
	}
	if lr == nil {
		e.mu.Unlock()
		return ErrNoRun
	}
	lr.plan = nil
	ch := lr.planCh
	lr.planCh = nil
	lr.status = domain.RunRunning
	threadID := lr.threadID
	var thread domain.Thread
	updateMode := decision == "approve" && lr.thread.ApprovalMode == domain.ApprovalPlan
	if updateMode {
		lr.thread.ApprovalMode = domain.ApprovalBuild
		thread = lr.thread
	}
	e.mu.Unlock()
	if updateMode {
		_ = e.store.UpdateThread(thread)
	}
	if ch != nil {
		ch <- PlanResolution{Decision: decision, Feedback: feedback}
	}
	e.notify(threadID)
	return nil
}

// ResolveQuestion answers a waiting question group.
func (e *Engine) ResolveQuestion(response QuestionResponse) error {
	e.mu.Lock()
	var lr *liveRun
	for _, run := range e.runs {
		if run.question != nil && run.question.ID == response.ID {
			lr = run
			break
		}
	}
	if lr == nil {
		e.mu.Unlock()
		return ErrNoRun
	}
	lr.question = nil
	ch := lr.questionCh
	lr.questionCh = nil
	lr.status = domain.RunRunning
	threadID := lr.threadID
	e.mu.Unlock()
	if ch != nil {
		ch <- response
	}
	e.notify(threadID)
	return nil
}
