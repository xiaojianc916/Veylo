// Package conversation owns threads and the persistent session log.
//
// It is the only feature that writes session_events; the agent reaches the log
// through the store.EventLog port, so the agent never sees SQL. Thread
// metadata (title, pin, archive, unread) lives in an ordinary table because
// replaying the agent does not need it.
package conversation

import (
	"context"
	"embed"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/contract"
	convview "veylo/internal/features/conversation/view"
	"veylo/internal/kit/errs"
	"veylo/internal/workbench"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migrations returns this module's tables.
func Migrations() []db.Migration {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		panic(err)
	}
	var out []db.Migration
	for _, e := range entries {
		data, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			panic(err)
		}
		out = append(out, db.Migration{
			Module: "conversation", Version: len(out) + 1, Name: e.Name(), SQL: string(data),
		})
	}
	return out
}

// Deps are the module's collaborators.
type Deps struct {
	DB  *db.DB
	Bus *bus.Bus
	// Open opens a session for a thread; the composition root wires it to the
	// agent runtime.
	Open SessionOpener
	// Time is the clock; nil uses the wall clock.
	Time func() time.Time
	// Sidebar and SideChat render this module's regions of the shell. The app
	// owns the view state, so it supplies the models; the module owns the
	// contributions and their When conditions.
	Sidebar  func() *convview.Sidebar
	SideChat func() *convview.SideChat
}

// Session is the part of a session actor the service uses.
type Session interface {
	Append(ctx context.Context, events ...core.SessionEvent) error
	Submit(ctx context.Context, in session.TurnInput) error
	Subscribe(opts session.SubOptions) *session.Subscription
	Seq() uint64
	Cancel(reason string)
	Snapshot() session.Projection
	Close()
}

// SessionOpener opens a session for a thread.
type SessionOpener func(ctx context.Context, id core.SessionID) (Session, error)

// Module is the feature module.
type Module struct {
	deps Deps

	mu       sync.Mutex
	sessions map[contract.ThreadID]Session
	watchers map[contract.ThreadID]context.CancelFunc
}

// New returns the module.
func New(deps Deps) *Module {
	if deps.Time == nil {
		deps.Time = time.Now
	}
	return &Module{
		deps: deps, sessions: map[contract.ThreadID]Session{},
		watchers: map[contract.ThreadID]context.CancelFunc{},
	}
}

// Name implements the module contract.
func (m *Module) Name() string { return "conversation" }

// Migrations implements the module contract.
func (m *Module) Migrations() []db.Migration { return Migrations() }

// Contribute implements the module contract. The timeline, composer and
// interaction cards are rendered by the conversation view; until
// then this module has no UI contribution to register.
// Contribute registers the conversation's sidebar section and side-chat pane.
func (m *Module) Contribute(r *workbench.Registry) {
	if m.deps.Sidebar != nil {
		_ = r.Add(workbench.Contribution{
			ID: "conversation.sidebar", Slot: contract.SlotSidebarSection,
			When: "!settings.open", Source: workbench.Builtin,
			Render: func(c *ui.Context, sc workbench.SlotContext) ui.Element {
				return m.deps.Sidebar().View(c)
			},
		})
	}
	if m.deps.SideChat != nil {
		_ = r.Add(workbench.Contribution{
			ID: "conversation.dock.side-chat", Slot: contract.SlotDockPanel,
			Title: convview.DockChatTitle(), Icon: "message-square",
			Rank: 10, When: "dock.surface",
			Source: workbench.Builtin,
			Render: func(c *ui.Context, sc workbench.SlotContext) ui.Element {
				return m.deps.SideChat().View(c)
			},
		})
	}
}

// Start marks threads that were running when the process died. The real
// repair happens when the session actor opens them.
func (m *Module) Start(ctx context.Context) error {
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET run_state = 'interrupted' WHERE run_state = 'running'`)
	return db.Classify(err)
}

// Stop closes every open session.
func (m *Module) Stop(ctx context.Context) error {
	m.mu.Lock()
	sessions := m.sessions
	watchers := m.watchers
	m.sessions = map[contract.ThreadID]Session{}
	m.watchers = map[contract.ThreadID]context.CancelFunc{}
	m.mu.Unlock()
	for _, cancel := range watchers {
		cancel()
	}
	for _, s := range sessions {
		s.Close()
	}
	return nil
}

// StartThread creates a thread and opens its root session.
func (m *Module) StartThread(ctx context.Context, spec contract.StartSpec) (contract.ThreadID, error) {
	now := m.deps.Time()
	id := contract.NewThreadID()
	title := spec.Title
	if title == "" {
		title = "New thread"
	}
	mode := string(spec.Mode)
	if mode == "" {
		mode = "ask"
	}
	if _, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO threads (id, title, workspace, folder, pinned, archived, unread, mode, headless, run_state, created_at, updated_at)
		 VALUES (?, ?, ?, '', 0, 0, 0, ?, ?, 'idle', ?, ?)`,
		string(id), title, string(spec.Workspace), mode, boolInt(spec.Headless), now.Unix(), now.Unix(),
	); err != nil {
		return "", db.Classify(err)
	}
	sess, err := m.open(ctx, id)
	if err != nil {
		return "", err
	}
	created := core.SessionCreatedData{
		Thread: string(id), Workspace: string(spec.Workspace), Origin: string(spec.Origin),
	}
	if err := sess.Append(ctx, core.SessionEvent{Type: core.TypeSessionCreated, Payload: encode(created)}); err != nil {
		return "", err
	}
	if m.deps.Bus != nil {
		bus.Publish(m.deps.Bus, contract.ThreadCreated{
			Thread: id, Workspace: spec.Workspace, Origin: spec.Origin, At: now,
		})
	}
	return id, nil
}

// Submit sends a user message to a thread, starting a turn. Submit while a turn
// runs queues a follow-up in the actor.
func (m *Module) Submit(ctx context.Context, id contract.ThreadID, text string) error {
	if _, err := m.Thread(ctx, id); err != nil {
		return err
	}
	sess, err := m.open(ctx, id)
	if err != nil {
		return err
	}
	thread, err := m.Thread(ctx, id)
	if err != nil {
		return err
	}
	return sess.Submit(ctx, session.TurnInput{
		Text: text, Mode: thread.Mode, Workspace: string(thread.Workspace),
	})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Session returns a thread's session, opening it if needed.
func (m *Module) Session(ctx context.Context, id contract.ThreadID) (Session, error) {
	return m.open(ctx, id)
}

// CloseSession drops a cached session and closes it, so the next Open picks up
// a new model configuration. The event log keeps the conversation.
func (m *Module) CloseSession(id contract.ThreadID) {
	m.mu.Lock()
	sess, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	cancel := m.watchers[id]
	delete(m.watchers, id)
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if ok {
		sess.Close()
	}
}

// open returns the thread's session, opening it on first use.
func (m *Module) open(ctx context.Context, id contract.ThreadID) (Session, error) {
	m.mu.Lock()
	if sess, ok := m.sessions[id]; ok {
		m.mu.Unlock()
		return sess, nil
	}
	m.mu.Unlock()
	if m.deps.Open == nil {
		return nil, errs.Newf(errs.ErrUnsupported, "conversation has no session opener")
	}
	sess, err := m.deps.Open(ctx, core.SessionID(id))
	if err != nil {
		return nil, errs.E(err, "open session for %s", id)
	}
	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()
	m.watchTurnEvents(id, sess)
	return sess, nil
}

// SetThreadMode switches a thread's permission posture. The next turn reads
// the stored mode, so an in-flight turn keeps the posture it started with.
func (m *Module) SetThreadMode(ctx context.Context, id contract.ThreadID, mode contract.Mode) error {
	if !mode.Valid() {
		return errs.Newf(errs.ErrInvalid, "unknown mode %q", mode)
	}
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET mode = ?, updated_at = ? WHERE id = ?`,
		string(mode), m.deps.Time().Unix(), string(id))
	return db.Classify(err)
}

// SetRunState records whether the thread has a turn in flight. A subscription
// to the session's turn events calls it.
func (m *Module) SetRunState(ctx context.Context, id contract.ThreadID, state string) error {
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET run_state = ?, updated_at = ? WHERE id = ?`,
		state, m.deps.Time().Unix(), string(id))
	return db.Classify(err)
}
