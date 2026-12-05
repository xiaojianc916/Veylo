// Package tasks owns background work: shell tasks, delegated agents, and
// workflow runs. The registry is the single source of truth for status,
// progress, stop control, and terminal notifications.
package tasks

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Kind is the kind of background work.
type Kind string

const (
	KindBash     Kind = "local_bash"
	KindAgent    Kind = "local_agent"
	KindWorkflow Kind = "workflow"
)

// Status is the lifecycle of a background task.
type Status string

const (
	Running   Status = "running"
	Completed Status = "completed"
	Failed    Status = "failed"
	Killed    Status = "killed"
)

// Task is one background unit.
type Task struct {
	ID             string    `json:"id"`
	ParentThreadID string    `json:"parent_thread_id"`
	Kind           Kind      `json:"kind"`
	Status         Status    `json:"status"`
	Title          string    `json:"title"`
	Description    string    `json:"description,omitempty"`
	ToolCallID     string    `json:"tool_call_id,omitempty"`
	OutputPath     string    `json:"output_path,omitempty"`
	Output         string    `json:"output,omitempty"`
	Error          string    `json:"error,omitempty"`
	StartedAt      time.Time `json:"started_at"`
	EndedAt        time.Time `json:"ended_at,omitempty"`
	LastProgressAt time.Time `json:"last_progress_at,omitempty"`
	Tokens         int       `json:"tokens,omitempty"`
	ToolUses       int       `json:"tool_uses,omitempty"`

	stop func(initiator string)
}

// Info is the serializable copy returned to callers.
type Info struct {
	ID             string    `json:"id"`
	ParentThreadID string    `json:"parent_thread_id"`
	Kind           Kind      `json:"kind"`
	Status         Status    `json:"status"`
	Title          string    `json:"title"`
	Description    string    `json:"description,omitempty"`
	ToolCallID     string    `json:"tool_call_id,omitempty"`
	OutputPath     string    `json:"output_path,omitempty"`
	Output         string    `json:"output,omitempty"`
	Error          string    `json:"error,omitempty"`
	StartedAt      time.Time `json:"started_at"`
	EndedAt        time.Time `json:"ended_at,omitempty"`
	LastProgressAt time.Time `json:"last_progress_at,omitempty"`
	Tokens         int       `json:"tokens,omitempty"`
	ToolUses       int       `json:"tool_uses,omitempty"`
}

// Registry tracks tasks and notifies listeners on every state change.
type Registry struct {
	mu        sync.Mutex
	tasks     map[string]*Task
	order     []string
	listeners map[int]func(Info)
	nextID    int
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{tasks: map[string]*Task{}, listeners: map[int]func(Info){}}
}

// Add registers a task.
func (r *Registry) Add(t Task) Info {
	if t.ID == "" {
		t.ID = fmt.Sprintf("task_%d", time.Now().UnixNano())
	}
	if t.StartedAt.IsZero() {
		t.StartedAt = time.Now()
	}
	if t.Status == "" {
		t.Status = Running
	}
	t.LastProgressAt = t.StartedAt
	r.mu.Lock()
	r.tasks[t.ID] = &t
	r.order = append(r.order, t.ID)
	info := t.info()
	fns := r.listenersLocked()
	r.mu.Unlock()
	notify(fns, info)
	return info
}

// Update mutates a task under the lock and returns its new info.
func (r *Registry) Update(id string, fn func(*Task)) (Info, bool) {
	r.mu.Lock()
	t := r.tasks[id]
	if t == nil {
		r.mu.Unlock()
		return Info{}, false
	}
	fn(t)
	info := t.info()
	fns := r.listenersLocked()
	r.mu.Unlock()
	notify(fns, info)
	return info, true
}

// Progress records a heartbeat.
func (r *Registry) Progress(id string) {
	_, _ = r.Update(id, func(t *Task) { t.LastProgressAt = time.Now() })
}

// Finish closes a task.
func (r *Registry) Finish(id string, status Status, errMsg string) (Info, bool) {
	return r.Update(id, func(t *Task) {
		t.Status = status
		t.Error = errMsg
		t.EndedAt = time.Now()
	})
}

// SetStop installs the cancellation hook.
func (r *Registry) SetStop(id string, stop func(initiator string)) {
	r.mu.Lock()
	if t := r.tasks[id]; t != nil {
		t.stop = stop
	}
	r.mu.Unlock()
}

// Stop cancels a running task. initiator is model, user, or system.
func (r *Registry) Stop(id, initiator string) bool {
	r.mu.Lock()
	t := r.tasks[id]
	if t == nil || t.Status != Running || t.stop == nil {
		r.mu.Unlock()
		return false
	}
	stop := t.stop
	r.mu.Unlock()
	stop(initiator)
	return true
}

// Get returns one task.
func (r *Registry) Get(id string) (Info, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.tasks[id]
	if t == nil {
		return Info{}, false
	}
	return t.info(), true
}

// List returns a parent's tasks, oldest first.
func (r *Registry) List(parentThreadID string) []Info {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Info
	for _, id := range r.order {
		t := r.tasks[id]
		if t == nil {
			continue
		}
		if parentThreadID != "" && t.ParentThreadID != parentThreadID {
			continue
		}
		out = append(out, t.info())
	}
	return out
}

// Subscribe registers a listener; it must not block.
func (r *Registry) Subscribe(fn func(Info)) func() {
	r.mu.Lock()
	id := r.nextID
	r.nextID++
	r.listeners[id] = fn
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.listeners, id)
		r.mu.Unlock()
	}
}

func (r *Registry) listenersLocked() []func(Info) {
	out := make([]func(Info), 0, len(r.listeners))
	for _, fn := range r.listeners {
		out = append(out, fn)
	}
	return out
}

func notify(fns []func(Info), info Info) {
	for _, fn := range fns {
		fn(info)
	}
}

func (t *Task) info() Info {
	return Info{
		ID: t.ID, ParentThreadID: t.ParentThreadID, Kind: t.Kind, Status: t.Status,
		Title: t.Title, Description: t.Description, ToolCallID: t.ToolCallID,
		OutputPath: t.OutputPath, Output: t.Output, Error: t.Error,
		StartedAt: t.StartedAt, EndedAt: t.EndedAt, LastProgressAt: t.LastProgressAt,
		Tokens: t.Tokens, ToolUses: t.ToolUses,
	}
}

// NotificationStatus maps a terminal status to the notification vocabulary.
func NotificationStatus(s Status) string {
	switch s {
	case Completed:
		return "completed"
	case Failed:
		return "failed"
	case Killed:
		return "killed"
	default:
		return "running"
	}
}

// FormatNotification renders ZCode's <task-notification> block. Only &, <, >
// are escaped; quotes stay readable.
func FormatNotification(t Info) string {
	var b strings.Builder
	b.WriteString("<task-notification>\n")
	fmt.Fprintf(&b, "task-id: %s\n", t.ID)
	if t.ToolCallID != "" {
		fmt.Fprintf(&b, "tool-use-id: %s\n", t.ToolCallID)
	}
	if t.OutputPath != "" {
		fmt.Fprintf(&b, "output-file: %s\n", t.OutputPath)
	}
	fmt.Fprintf(&b, "status: %s\n", NotificationStatus(t.Status))
	summary := t.Title
	if t.Status == Failed {
		reason := strings.TrimSpace(t.Error)
		if reason == "" {
			reason = "Unknown error"
		}
		summary = fmt.Sprintf("%s failed: %s", t.Title, reason)
	}
	fmt.Fprintf(&b, "summary: %s\n", escapeXML(summary))
	b.WriteString("note: A task-notification fires each time this task stops. The user can send it another message and resume it, so the same task-id may notify more than once.\n")
	if t.Status == Completed && strings.TrimSpace(t.Output) != "" {
		fmt.Fprintf(&b, "result: %s\n", escapeXML(t.Output))
	}
	if t.Status == Completed {
		fmt.Fprintf(&b, "<usage><subagent_tokens>%d</subagent_tokens><tool_uses>%d</tool_uses><duration_ms>%d</duration_ms></usage>\n",
			t.Tokens, t.ToolUses, t.EndedAt.Sub(t.StartedAt).Milliseconds())
	}
	b.WriteString("</task-notification>")
	return b.String()
}

func escapeXML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}
