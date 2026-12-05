package agent

import (
	"context"
	"strings"
	"time"

	"poietica/internal/agent/subagent"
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

// Subagents lists one parent thread's delegated investigations, oldest first.
// The manager is the source of truth; the dock consumes this projection.
func (e *Engine) Subagents(parentThreadID string) []SubagentInfo {
	if e.subagentsMgr == nil {
		return nil
	}
	list := e.subagentsMgr.List(parentThreadID)
	out := make([]SubagentInfo, 0, len(list))
	for _, info := range list {
		out = append(out, subagentInfoFrom(info))
	}
	return out
}

// Subagent returns one session's transcript.
func (e *Engine) Subagent(id string) (SubagentSession, bool) {
	if e.subagentsMgr == nil {
		return SubagentSession{}, false
	}
	session, ok := e.subagentsMgr.Get(id)
	if !ok {
		return SubagentSession{}, false
	}
	out := SubagentSession{
		ID: session.ID, ParentThreadID: session.ParentThreadID, CallID: session.ID,
		Title: session.Description, Task: session.Task, Status: subagentStatus(session.Status),
		Error: session.Error, StartedAt: session.StartedAt, EndedAt: session.EndedAt,
	}
	for _, m := range session.Messages {
		out.Messages = append(out.Messages, SubagentMessage{
			Role: m.Role, Text: m.Text, Tool: m.Tool, CallID: m.CallID, Status: m.Status, At: m.At,
		})
	}
	return out, true
}

// CancelSubagent stops one delegated investigation without touching the
// parent run.
func (e *Engine) CancelSubagent(id string) bool {
	if e.subagentsMgr == nil {
		return false
	}
	return e.subagentsMgr.Stop(id, "user")
}

func subagentInfoFrom(info subagent.Info) SubagentInfo {
	return SubagentInfo{
		ID: info.ID, ParentThreadID: info.ParentThreadID, CallID: info.ID,
		Title: info.Description, Task: info.Task, Status: subagentStatus(info.Status),
		Error: info.Error, StartedAt: info.StartedAt, EndedAt: info.EndedAt,
	}
}

func subagentStatus(s subagent.Status) SubagentStatus {
	switch s {
	case subagent.Completed:
		return SubagentCompleted
	case subagent.Failed:
		return SubagentFailed
	case subagent.Cancelled:
		return SubagentCancelled
	default:
		return SubagentRunning
	}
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
