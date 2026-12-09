// Package tasks is the single registry for work that outlives one tool call:
// background shell commands, background subagents and workflows. The model
// sees task IDs through Bash/TaskOutput/TaskStop, and the UI can list the same
// records without a second source of truth.
package tasks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/kit/id"
)

// Kind names what produced the task.
type Kind string

const (
	KindShell    Kind = "shell"
	KindAgent    Kind = "agent"
	KindWorkflow Kind = "workflow"
)

// Status is the task lifecycle. Terminal statuses never change again.
type Status string

const (
	StatusRunning   Status = "running"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

// Terminal reports whether status ends the task.
func (s Status) Terminal() bool {
	return s == StatusCompleted || s == StatusFailed || s == StatusCancelled
}

// Task is one background unit.
type Task struct {
	ID        string         `json:"id"`
	Kind      Kind           `json:"kind"`
	Title     string         `json:"title"`
	Session   core.SessionID `json:"session,omitempty"`
	Call      core.CallID    `json:"call,omitempty"`
	Command   string         `json:"command,omitempty"`
	Output    string         `json:"output,omitempty"`
	Status    Status         `json:"status"`
	ExitCode  int            `json:"exitCode"`
	Error     string         `json:"error,omitempty"`
	StartedAt time.Time      `json:"startedAt"`
	EndedAt   time.Time      `json:"endedAt,omitempty"`
	stop      func() bool
}

// Done reports a terminal task.
func (t Task) Done() bool { return t.Status.Terminal() }

// Registry holds tasks in memory and their output on disk. It is safe for
// concurrent use by tool goroutines, the session actor and the UI.
type Registry struct {
	mu    sync.Mutex
	dir   string
	tasks map[string]*Task
	order []string
}

// New returns a registry. dir is where output files live; empty uses a
// per-process temporary directory.
func New(dir string) *Registry {
	if strings.TrimSpace(dir) == "" {
		dir = filepath.Join(os.TempDir(), "veylo-tasks")
	}
	return &Registry{dir: dir, tasks: map[string]*Task{}}
}

// Dir is where output files are written.
func (r *Registry) Dir() string { return r.dir }

// Create allocates a task and its output path.
func (r *Registry) Create(kind Kind, title string, session core.SessionID, call core.CallID) Task {
	now := time.Now()
	task := &Task{
		ID:        string(id.New()),
		Kind:      kind,
		Title:     title,
		Session:   session,
		Call:      call,
		Status:    StatusRunning,
		StartedAt: now,
	}
	task.Output = filepath.Join(r.dir, string(task.ID)+".log")
	r.mu.Lock()
	r.tasks[task.ID] = task
	r.order = append(r.order, task.ID)
	r.mu.Unlock()
	return *task
}

// Attach installs the stop function, which is how Bash and subagents expose
// cancellation without the registry knowing their internals.
func (r *Registry) Attach(taskID string, stop func() bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if task, ok := r.tasks[taskID]; ok {
		task.stop = stop
	}
}

// Finish moves a task to a terminal state. A second Finish is ignored, so a
// stop racing a natural exit cannot overwrite the real outcome.
func (r *Registry) Finish(taskID string, status Status, exitCode int, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskID]
	if !ok || task.Status.Terminal() {
		return
	}
	task.Status = status
	task.ExitCode = exitCode
	if err != nil {
		task.Error = err.Error()
	}
	task.EndedAt = time.Now()
}

// Progress updates mutable fields a running task wants to expose.
func (r *Registry) Progress(taskID string, fn func(*Task)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if task, ok := r.tasks[taskID]; ok {
		fn(task)
	}
}

// Get returns a copy.
func (r *Registry) Get(taskID string) (Task, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskID]
	if !ok {
		return Task{}, false
	}
	return *task, true
}

// List returns tasks newest first, optionally filtered by session.
func (r *Registry) List(session core.SessionID) []Task {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Task, 0, len(r.order))
	for i := len(r.order) - 1; i >= 0; i-- {
		task := r.tasks[r.order[i]]
		if task == nil || (session != "" && task.Session != session) {
			continue
		}
		out = append(out, *task)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out
}

// Stop cancels a running task. It reports whether a stop was issued.
func (r *Registry) Stop(taskID string) bool {
	r.mu.Lock()
	task, ok := r.tasks[taskID]
	if !ok || task.Status.Terminal() {
		r.mu.Unlock()
		return false
	}
	stop := task.stop
	r.mu.Unlock()
	if stop == nil {
		r.Finish(taskID, StatusCancelled, -1, nil)
		return true
	}
	if !stop() {
		return false
	}
	// Stop is the user's decision; the task's own wait goroutine may report a
	// kill-induced failure later, which must not overwrite this status.
	r.Finish(taskID, StatusCancelled, -1, nil)
	return true
}

// StopAll cancels every running task, for session close or app exit.
func (r *Registry) StopAll(session core.SessionID) int {
	var ids []string
	r.mu.Lock()
	for _, taskID := range r.order {
		task := r.tasks[taskID]
		if task != nil && !task.Status.Terminal() && (session == "" || task.Session == session) {
			ids = append(ids, taskID)
		}
	}
	r.mu.Unlock()
	stopped := 0
	for _, taskID := range ids {
		if r.Stop(taskID) {
			stopped++
		}
	}
	return stopped
}

// Output reads the task's output file, capped at maxBytes. A missing file is
// an empty output rather than an error: a command that has not written yet is
// still running.
func (r *Registry) Output(taskID string, maxBytes int64) (string, Task, error) {
	task, ok := r.Get(taskID)
	if !ok {
		return "", Task{}, fmt.Errorf("unknown task %q", taskID)
	}
	if maxBytes <= 0 {
		maxBytes = 64 << 10
	}
	file, err := os.Open(task.Output)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", task, nil
		}
		return "", task, err
	}
	defer file.Close()
	buf := make([]byte, maxBytes)
	n, _ := file.Read(buf)
	text := string(buf[:n])
	info, err := file.Stat()
	if err == nil && info.Size() > int64(n) {
		text += fmt.Sprintf("\n[output truncated: showing %d of %d bytes]", n, info.Size())
	}
	return text, task, nil
}

// FormatNotification renders the ZCode-shaped task notification the parent
// conversation receives when a background task settles.
func FormatNotification(task Task, summary string) string {
	var b strings.Builder
	b.WriteString("<task-notification>\n")
	fmt.Fprintf(&b, "task-id: %s\n", task.ID)
	fmt.Fprintf(&b, "kind: %s\n", task.Kind)
	fmt.Fprintf(&b, "status: %s\n", task.Status)
	if task.Title != "" {
		fmt.Fprintf(&b, "title: %s\n", task.Title)
	}
	if task.Output != "" {
		fmt.Fprintf(&b, "output-file: %s\n", task.Output)
	}
	if task.Error != "" {
		fmt.Fprintf(&b, "error: %s\n", task.Error)
	}
	if summary != "" {
		b.WriteString("summary:\n")
		b.WriteString(summary)
		b.WriteString("\n")
	}
	b.WriteString("</task-notification>")
	return b.String()
}
