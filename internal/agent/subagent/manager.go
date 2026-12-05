package subagent

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/tasks"
	"poietica/internal/domain"
)

// Status is a child session's lifecycle.
type Status string

const (
	Running   Status = "running"
	Completed Status = "completed"
	Failed    Status = "failed"
	Cancelled Status = "cancelled"
)

// Message is one transcript line mirrored to the parent dock.
type Message struct {
	Role   string    `json:"role"`
	Text   string    `json:"text,omitempty"`
	Tool   string    `json:"tool,omitempty"`
	CallID string    `json:"call_id,omitempty"`
	Status string    `json:"status,omitempty"`
	At     time.Time `json:"at"`
}

// RunRequest is what the child loop needs.
type RunRequest struct {
	AgentID        string
	ParentThreadID string
	ChildSessionID string
	AgentType      string
	Description    string
	Prompt         string
	Workspace      string
	ProfileID      string
	RunID          string
	Mode           domain.ApprovalMode
	Depth          int
	Background     bool
	TraceID        core.TraceID
	Definition     Definition
	Report         func(Message)
	Progress       func()
}

// RunResult is the child's final report and accounting.
type RunResult struct {
	Text     string
	Usage    domain.Usage
	ToolUses int
	Error    string
}

// Runner executes a child turn. The runtime implements it.
type Runner interface {
	Run(ctx context.Context, req RunRequest) (RunResult, error)
}

// Session is one delegated run.
type Session struct {
	ID             string
	ParentThreadID string
	ChildSessionID string
	AgentType      string
	Description    string
	Task           string
	Status         Status
	Error          string
	Background     bool
	StartedAt      time.Time
	EndedAt        time.Time
	Messages       []Message
	Usage          domain.Usage
	ToolUses       int
	Result         string
	Pending        []string

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// Info is the list entry used by the dock.
type Info struct {
	ID             string
	ParentThreadID string
	ChildSessionID string
	AgentType      string
	Description    string
	Task           string
	Status         Status
	Error          string
	Background     bool
	StartedAt      time.Time
	EndedAt        time.Time
	Usage          domain.Usage
	ToolUses       int
	Result         string
}

// Manager owns child sessions.
type Manager struct {
	runner    Runner
	tasks     *tasks.Registry
	mu        sync.Mutex
	sessions  map[string]*Session
	order     []string
	listeners map[int]func(Info)
	nextID    int
}

// NewManager builds a manager. tasks may be nil.
func NewManager(runner Runner, taskRegistry *tasks.Registry) *Manager {
	return &Manager{
		runner: runner, tasks: taskRegistry,
		sessions: map[string]*Session{}, listeners: map[int]func(Info){},
	}
}

// SetRunner replaces the child loop (used when the runtime is wired after the
// manager, and by tests).
func (m *Manager) SetRunner(r Runner) {
	m.mu.Lock()
	m.runner = r
	m.mu.Unlock()
}

// Start launches a child. background only affects the returned info and the
// caller's waiting strategy; the child always runs asynchronously.
func (m *Manager) Start(parent context.Context, req RunRequest) (Info, error) {
	m.mu.Lock()
	runner := m.runner
	m.mu.Unlock()
	if runner == nil {
		return Info{}, core.Errorf(core.ErrConfiguration, "subagent runner is not configured")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return Info{}, core.Errorf(core.ErrConfiguration, "subagent prompt is empty")
	}
	if req.AgentID == "" {
		req.AgentID = core.NewID("agent")
	}
	if req.ChildSessionID == "" {
		req.ChildSessionID = "sess_subagent_" + req.AgentID
	}
	if req.Description == "" {
		req.Description = titleFromPrompt(req.Prompt)
	}
	ctx, cancel := context.WithCancel(parent)
	s := &Session{
		ID: req.AgentID, ParentThreadID: req.ParentThreadID, ChildSessionID: req.ChildSessionID,
		AgentType: req.AgentType, Description: req.Description, Task: req.Prompt,
		Status: Running, Background: req.Definition.Background,
		StartedAt: time.Now(), ctx: ctx, cancel: cancel, done: make(chan struct{}),
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.order = append(m.order, s.ID)
	m.mu.Unlock()

	if m.tasks != nil {
		info := m.tasks.Add(tasks.Task{
			ID: s.ID, ParentThreadID: s.ParentThreadID, Kind: tasks.KindAgent,
			Title: s.Description, Description: s.Description, StartedAt: s.StartedAt,
		})
		_ = info
		m.tasks.SetStop(s.ID, func(initiator string) {
			m.stop(s, initiator)
		})
	}
	m.notify(s)

	req.Report = func(msg Message) { m.appendMessage(s.ID, msg) }
	req.Progress = func() {
		if m.tasks != nil {
			m.tasks.Progress(s.ID)
		}
	}
	go func() {
		defer close(s.done)
		result, err := runner.Run(ctx, req)
		status := Completed
		errMsg := result.Error
		if err != nil {
			errMsg = err.Error()
			status = Failed
			if ctx.Err() != nil {
				status = Cancelled
			}
		}
		m.finish(s, status, errMsg, result)
	}()
	return s.info(), nil
}

// Wait blocks until the child ends or ctx is done.
func (m *Manager) Wait(ctx context.Context, id string) (Info, error) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return Info{}, core.Errorf(core.ErrToolNotFound, "subagent %s does not exist", id)
	}
	select {
	case <-s.done:
		return m.GetInfo(id), nil
	case <-ctx.Done():
		return m.GetInfo(id), ctx.Err()
	}
}

// Stop cancels a running child.
func (m *Manager) Stop(id, initiator string) bool {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil || s.Status != Running {
		return false
	}
	m.stop(s, initiator)
	return true
}

func (m *Manager) stop(s *Session, initiator string) {
	if s.cancel != nil {
		s.cancel()
	}
	if m.tasks != nil {
		m.tasks.Finish(s.ID, tasks.Killed, "stopped by "+initiator)
	}
}

// StopAll cancels every running child. Used on application quit.
func (m *Manager) StopAll(initiator string) {
	m.mu.Lock()
	var running []*Session
	for _, s := range m.sessions {
		if s.Status == Running {
			running = append(running, s)
		}
	}
	m.mu.Unlock()
	for _, s := range running {
		m.stop(s, initiator)
	}
}

// Steer queues a message for the child's next round boundary.
func (m *Manager) Steer(id, text string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[id]
	if s == nil || s.Status != Running {
		return false
	}
	s.Pending = append(s.Pending, text)
	return true
}

// DrainSteering returns and clears pending messages.
func (m *Manager) DrainSteering(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[id]
	if s == nil || len(s.Pending) == 0 {
		return nil
	}
	out := append([]string(nil), s.Pending...)
	s.Pending = nil
	return out
}

// List returns a parent's children oldest first.
func (m *Manager) List(parentThreadID string) []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Info
	for _, id := range m.order {
		s := m.sessions[id]
		if s == nil || (parentThreadID != "" && s.ParentThreadID != parentThreadID) {
			continue
		}
		out = append(out, s.info())
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out
}

// Get returns a session copy with its transcript.
func (m *Manager) Get(id string) (Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[id]
	if s == nil {
		return Session{}, false
	}
	copied := *s
	copied.Messages = append([]Message(nil), s.Messages...)
	copied.Pending = append([]string(nil), s.Pending...)
	copied.cancel = nil
	return copied, true
}

// GetInfo returns one child's info.
func (m *Manager) GetInfo(id string) Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[id]; s != nil {
		return s.info()
	}
	return Info{}
}

// Subscribe registers a listener for status changes.
func (m *Manager) Subscribe(fn func(Info)) func() {
	m.mu.Lock()
	id := m.nextID
	m.nextID++
	m.listeners[id] = fn
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		delete(m.listeners, id)
		m.mu.Unlock()
	}
}

func (m *Manager) appendMessage(id string, msg Message) {
	if msg.At.IsZero() {
		msg.At = time.Now()
	}
	m.mu.Lock()
	s := m.sessions[id]
	if s != nil {
		s.Messages = append(s.Messages, msg)
		if len(s.Messages) > 500 {
			s.Messages = s.Messages[len(s.Messages)-500:]
		}
	}
	m.mu.Unlock()
	if s != nil {
		m.notify(s)
	}
}

func (m *Manager) finish(s *Session, status Status, errMsg string, result RunResult) {
	m.mu.Lock()
	s.Status = status
	s.Error = errMsg
	s.EndedAt = time.Now()
	s.Usage = result.Usage
	s.ToolUses = result.ToolUses
	s.Result = result.Text
	info := s.info()
	m.mu.Unlock()
	if m.tasks != nil {
		ts := tasks.Completed
		switch status {
		case Failed:
			ts = tasks.Failed
		case Cancelled:
			ts = tasks.Killed
		}
		if _, ok := m.tasks.Finish(s.ID, ts, errMsg); ok {
			if _, ok := m.tasks.Update(s.ID, func(t *tasks.Task) {
				t.Output = result.Text
				t.Tokens = result.Usage.Input + result.Usage.Output
				t.ToolUses = result.ToolUses
			}); !ok {
				// best effort
			}
		}
	}
	m.notifyInfo(info)
}

func (m *Manager) notify(s *Session) { m.notifyInfo(s.info()) }

func (m *Manager) notifyInfo(info Info) {
	m.mu.Lock()
	fns := make([]func(Info), 0, len(m.listeners))
	for _, fn := range m.listeners {
		fns = append(fns, fn)
	}
	m.mu.Unlock()
	for _, fn := range fns {
		fn(info)
	}
}

func (s *Session) info() Info {
	return Info{
		ID: s.ID, ParentThreadID: s.ParentThreadID, ChildSessionID: s.ChildSessionID,
		AgentType: s.AgentType, Description: s.Description, Task: s.Task,
		Status: s.Status, Error: s.Error, Background: s.Background,
		StartedAt: s.StartedAt, EndedAt: s.EndedAt, Usage: s.Usage, ToolUses: s.ToolUses, Result: s.Result,
	}
}

func titleFromPrompt(prompt string) string {
	line := strings.TrimSpace(strings.Split(prompt, "\n")[0])
	if line == "" {
		return "Subagent"
	}
	runes := []rune(line)
	if len(runes) > 48 {
		return string(runes[:48]) + "…"
	}
	return line
}
