package session

import (
	"errors"
	"fmt"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/domain"
	"poietica/internal/store"
)

// Session is a thread plus its folded event projection. Events is the full
// log; callers that only need current state read Projection.
type Session struct {
	ID         string
	Thread     domain.Thread
	Projection core.SessionProjection
	Events     []core.Event
}

// Summary is a list row for session pickers and diagnostics.
type Summary struct {
	ID           string
	Title        string
	Workspace    string
	Mode         string
	Status       core.SessionStatus
	TurnCount    int
	MessageCount int
	UpdatedAt    time.Time
}

// Manager owns session lifecycle on top of the store and event log.
type Manager struct {
	store   *store.Store
	events  core.EventStore
	reducer core.Reducer
}

// NewManager builds a session manager.
func NewManager(st *store.Store, events core.EventStore) *Manager {
	return &Manager{store: st, events: events}
}

// Events exposes the event store for callers that need raw replay.
func (m *Manager) Events() core.EventStore { return m.events }

// Create registers a new session. If t.ID is empty a thread is created. The
// session_created event is the first entry of the log.
func (m *Manager) Create(t domain.Thread) (Session, error) {
	if t.ID == "" {
		created, err := m.store.CreateThread(t)
		if err != nil {
			return Session{}, err
		}
		t = created
	} else if _, err := m.store.GetThread(t.ID); err != nil {
		return Session{}, err
	}
	window := m.contextWindow()
	ev, err := m.events.Append(core.NewEvent(t.ID, "", core.NewTraceID(), core.EventSessionCreated, core.SessionPayload{
		Mode: string(t.ApprovalMode), ContextWindow: window,
	}))
	if err != nil {
		return Session{}, err
	}
	return m.assemble(t, []core.Event{ev})
}

// Resume loads an existing session. Legacy threads with no event log get a
// synthetic session_created entry so projections and replay work uniformly.
func (m *Manager) Resume(id string) (Session, error) {
	t, err := m.store.GetThread(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Session{}, core.Errorf(core.ErrSessionNotFound, "session %s does not exist", id)
		}
		return Session{}, err
	}
	events, err := m.events.List(id)
	if err != nil {
		return Session{}, err
	}
	if len(events) == 0 {
		ev, err := m.events.Append(core.NewEvent(id, "", core.NewTraceID(), core.EventSessionCreated, core.SessionPayload{
			Mode: string(t.ApprovalMode), ContextWindow: m.contextWindow(),
		}))
		if err != nil {
			return Session{}, err
		}
		events = append(events, ev)
	}
	return m.assemble(t, events)
}

// Get is an alias for Resume used by read-only callers.
func (m *Manager) Get(id string) (Session, error) { return m.Resume(id) }

// Fork copies the thread and its event log up to upToSeq into a new session.
func (m *Manager) Fork(id string, upToSeq int64, title string) (Session, error) {
	src, err := m.store.GetThread(id)
	if err != nil {
		return Session{}, err
	}
	forked, err := m.store.ForkThread(id, upToSeq, title)
	if err != nil {
		return Session{}, err
	}
	// A fork is a new session: the materialized thread/messages are copied by
	// the store, and the event log records the parent link. The parent log is
	// not cloned: duplicating events under new ids would create two divergent
	// copies of the same facts.
	ev, err := m.events.Append(core.NewEvent(forked.ID, "", core.NewTraceID(), core.EventSessionForked, core.SessionPayload{
		Mode: string(forked.ApprovalMode), ParentID: src.ID, ForkPoint: upToSeq,
	}))
	if err != nil {
		return Session{}, err
	}
	_ = ev
	events, err := m.events.List(forked.ID)
	if err != nil {
		return Session{}, err
	}
	return m.assemble(forked, events)
}

// List returns session summaries, newest first.
func (m *Manager) List(filter domain.ThreadFilter) ([]Summary, error) {
	threads, err := m.store.ListThreads(filter)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(threads))
	for _, t := range threads {
		events, err := m.events.List(t.ID)
		if err != nil {
			return nil, err
		}
		p := m.reducer.Reduce(events)
		out = append(out, Summary{
			ID: t.ID, Title: t.Title, Workspace: t.Workspace,
			Mode: string(t.ApprovalMode), Status: p.Status,
			TurnCount: p.TurnCount, MessageCount: t.MessageCount, UpdatedAt: t.UpdatedAt,
		})
	}
	return out, nil
}

// Append records one event. The caller supplies turn and trace ids so the
// whole operation (model, tools, hooks, subagents) shares one trace.
func (m *Manager) Append(sessionID, turnID string, traceID core.TraceID, typ core.EventType, payload any) (core.Event, error) {
	return m.events.Append(core.NewEvent(sessionID, turnID, traceID, typ, payload))
}

// Projection folds the current log.
func (m *Manager) Projection(sessionID string) (core.SessionProjection, error) {
	events, err := m.events.List(sessionID)
	if err != nil {
		return core.SessionProjection{}, err
	}
	return m.reducer.Reduce(events), nil
}

// RewindConversation deletes messages after seq and records the rewind. The
// event log is never deleted; the projection keeps the boundary.
func (m *Manager) RewindConversation(sessionID string, seq int64, reason string) error {
	if _, err := m.store.GetThread(sessionID); err != nil {
		return err
	}
	if err := m.store.DeleteMessagesFrom(sessionID, seq); err != nil {
		return err
	}
	_, err := m.Append(sessionID, "", core.NewTraceID(), core.EventRewind, core.RewindPayload{
		ToSequence: seq, Scope: "conversation", Reason: reason,
	})
	return err
}

// Close records session_ended. It does not delete anything.
func (m *Manager) Close(sessionID string) error {
	_, err := m.Append(sessionID, "", core.NewTraceID(), core.EventSessionEnded, nil)
	return err
}

func (m *Manager) assemble(t domain.Thread, events []core.Event) (Session, error) {
	p := m.reducer.Reduce(events)
	if p.ID == "" {
		p.ID = t.ID
	}
	if p.Mode == "" {
		p.Mode = string(t.ApprovalMode)
	}
	if p.ContextWindow == 0 {
		p.ContextWindow = m.contextWindow()
	}
	return Session{ID: t.ID, Thread: t, Projection: p, Events: events}, nil
}

func (m *Manager) contextWindow() int {
	if v, ok := m.store.GetSetting("agent.context_budget"); ok {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			return n
		}
	}
	return 200000
}
