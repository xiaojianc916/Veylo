package agent

import (
	"context"
	"sort"
	"strings"
	"time"
)

// Subagent sessions are the in-memory transcripts behind the dock's 子代理
// tab group. The parent run's tool call id is the session id, so a tool card
// and a dock tab name the same agent.
type SubagentStatus string

const (
	SubagentRunning   SubagentStatus = "running"
	SubagentCompleted SubagentStatus = "completed"
	SubagentFailed    SubagentStatus = "failed"
	SubagentCancelled SubagentStatus = "cancelled"
)

// SubagentMessage is one line of a subagent transcript.
type SubagentMessage struct {
	Role   string
	Text   string
	Tool   string
	CallID string
	Status string
	At     time.Time
}

// SubagentSession is one delegated investigation.
type SubagentSession struct {
	ID             string
	ParentThreadID string
	CallID         string
	Title          string
	Task           string
	Status         SubagentStatus
	Error          string
	StartedAt      time.Time
	EndedAt        time.Time
	Messages       []SubagentMessage
	cancel         context.CancelFunc
}

// SubagentInfo is the list entry shown by the dock tabs.
type SubagentInfo struct {
	ID             string
	ParentThreadID string
	CallID         string
	Title          string
	Task           string
	Status         SubagentStatus
	Error          string
	StartedAt      time.Time
	EndedAt        time.Time
}

func (e *Engine) startSubagent(session *SubagentSession) {
	e.mu.Lock()
	e.subagents[session.ID] = session
	e.subagentOrder = append(e.subagentOrder, session.ID)
	e.mu.Unlock()
	e.notify(session.ParentThreadID)
}

func (e *Engine) finishSubagent(session *SubagentSession, status SubagentStatus, errMsg string) {
	e.mu.Lock()
	if current := e.subagents[session.ID]; current != nil {
		current.Status = status
		current.Error = errMsg
		current.EndedAt = time.Now()
	}
	e.mu.Unlock()
	e.notify(session.ParentThreadID)
}

func (e *Engine) appendSubagentMessage(session *SubagentSession, message SubagentMessage) {
	if message.At.IsZero() {
		message.At = time.Now()
	}
	e.mu.Lock()
	if current := e.subagents[session.ID]; current != nil {
		current.Messages = append(current.Messages, message)
	}
	e.mu.Unlock()
	e.notify(session.ParentThreadID)
}

// Subagents lists one parent thread's delegated investigations, oldest first.
func (e *Engine) Subagents(parentThreadID string) []SubagentInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]SubagentInfo, 0)
	for _, id := range e.subagentOrder {
		session := e.subagents[id]
		if session == nil || session.ParentThreadID != parentThreadID {
			continue
		}
		out = append(out, session.info())
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out
}

// Subagent returns one session's transcript.
func (e *Engine) Subagent(id string) (SubagentSession, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	session := e.subagents[id]
	if session == nil {
		return SubagentSession{}, false
	}
	copied := *session
	copied.Messages = append([]SubagentMessage(nil), session.Messages...)
	return copied, true
}

// CancelSubagent stops one delegated investigation without touching the
// parent run.
func (e *Engine) CancelSubagent(id string) bool {
	e.mu.Lock()
	session := e.subagents[id]
	if session == nil || session.Status != SubagentRunning || session.cancel == nil {
		e.mu.Unlock()
		return false
	}
	cancel := session.cancel
	e.mu.Unlock()
	cancel()
	return true
}

func (s *SubagentSession) info() SubagentInfo {
	return SubagentInfo{
		ID:             s.ID,
		ParentThreadID: s.ParentThreadID,
		CallID:         s.CallID,
		Title:          s.Title,
		Task:           s.Task,
		Status:         s.Status,
		Error:          s.Error,
		StartedAt:      s.StartedAt,
		EndedAt:        s.EndedAt,
	}
}

func subagentTitle(task string) string {
	line := strings.TrimSpace(strings.Split(task, "\n")[0])
	if line == "" {
		return "子代理"
	}
	runes := []rune(line)
	if len(runes) > 48 {
		return string(runes[:48]) + "…"
	}
	return line
}
