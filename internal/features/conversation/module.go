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

type Deps struct {
	DB    *db.DB
	Bus   *bus.Bus
	Blobs interface {
		UnrefOwner(ctx context.Context, owner string) error
	}
	Open     SessionOpener
	Time     func() time.Time
	Sidebar  func() *convview.Sidebar
	SideChat func() *convview.SideChat
}

type Session interface {
	Append(ctx context.Context, events ...core.SessionEvent) error
	Submit(ctx context.Context, in session.TurnInput) error
	Subscribe(opts session.SubOptions) *session.Subscription
	Seq() uint64
	Cancel(reason string)
	Snapshot() session.Projection
	Recent(limit int) []core.SessionEvent
	Respond(ctx context.Context, id core.InteractionID, resp core.Response) error
	Rewind(ctx context.Context, turn core.TurnID, keep map[string]bool) (session.RestoreResult, error)
	PlanRestore(ctx context.Context, turn core.TurnID) (session.RestorePlan, error)
	ID() core.SessionID
	Fork(ctx context.Context, atSeq uint64) (*session.Actor, error)
	ForkTurn(ctx context.Context, userMsg string) (*session.Actor, error)
	Close()
}

type SessionOpener func(ctx context.Context, id core.SessionID) (Session, error)

type Module struct {
	deps Deps

	mu       sync.Mutex
	sessions map[contract.ThreadID]Session
	watchers map[contract.ThreadID]context.CancelFunc
}

func New(deps Deps) *Module {
	if deps.Time == nil {
		deps.Time = time.Now
	}
	return &Module{
		deps: deps, sessions: map[contract.ThreadID]Session{},
		watchers: map[contract.ThreadID]context.CancelFunc{},
	}
}

func (m *Module) Name() string { return "conversation" }

func (m *Module) Migrations() []db.Migration { return Migrations() }

func (m *Module) Contribute(r *workbench.Registry) {
	if m.deps.Sidebar != nil {
		_ = r.Add(workbench.Contribution{
			ID: "conversation.sidebar", Slot: contract.SlotSidebarSection,
			When: "!settings.open", Source: workbench.Builtin,
			Render: func(sc workbench.SlotContext) ui.Element {
				return m.deps.Sidebar().View()
			},
		})
	}
	if m.deps.SideChat != nil {
		_ = r.Add(workbench.Contribution{
			ID: "conversation.dock.side-chat", Slot: contract.SlotDockPanel,
			Title: convview.DockChatTitle(), Icon: "message-square",
			Rank: 10, When: "dock.surface",
			Source: workbench.Builtin,
			Render: func(sc workbench.SlotContext) ui.Element {
				return m.deps.SideChat().View()
			},
		})
	}
}

func (m *Module) Start(ctx context.Context) error {
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET run_state = 'interrupted' WHERE run_state = 'running'`)
	return db.Classify(err)
}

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

func (m *Module) Session(ctx context.Context, id contract.ThreadID) (Session, error) {
	return m.open(ctx, id)
}

// AppendEvent writes an event through the session actor, which assigns the
// sequence. Modules that must record a fact they observed (the change tracker,
// for instance) go through here instead of the event log, keeping one writer.
func (m *Module) AppendEvent(ctx context.Context, id contract.ThreadID, events ...core.SessionEvent) error {
	sess, err := m.open(ctx, id)
	if err != nil {
		return err
	}
	return sess.Append(ctx, events...)
}

func (m *Module) Recent(ctx context.Context, id contract.ThreadID, limit int) ([]core.SessionEvent, error) {
	sess, err := m.open(ctx, id)
	if err != nil {
		return nil, err
	}
	return sess.Recent(limit), nil
}

func (m *Module) Respond(ctx context.Context, id contract.ThreadID, interaction core.InteractionID, resp core.Response) error {
	sess, err := m.open(ctx, id)
	if err != nil {
		return err
	}
	return sess.Respond(ctx, interaction, resp)
}

func (m *Module) PlanRestore(ctx context.Context, id contract.ThreadID, turn core.TurnID) (session.RestorePlan, error) {
	sess, err := m.open(ctx, id)
	if err != nil {
		return session.RestorePlan{}, err
	}
	return sess.PlanRestore(ctx, turn)
}

func (m *Module) Rewind(ctx context.Context, id contract.ThreadID, turn core.TurnID, keep map[string]bool) (session.RestoreResult, error) {
	sess, err := m.open(ctx, id)
	if err != nil {
		return session.RestoreResult{}, err
	}
	return sess.Rewind(ctx, turn, keep)
}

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

func (m *Module) open(ctx context.Context, id contract.ThreadID) (Session, error) {
	m.mu.Lock()
	if sess, ok := m.sessions[id]; ok {
		if actor, idle := sess.(interface{ Closed() bool }); !idle || !actor.Closed() {
			m.mu.Unlock()
			m.touchOpened(ctx, id)
			return sess, nil
		}
		delete(m.sessions, id)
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
	m.touchOpened(ctx, id)
	return sess, nil
}

func (m *Module) touchOpened(ctx context.Context, id contract.ThreadID) {
	now := m.deps.Time().Unix()
	_, _ = m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET last_opened_at = ? WHERE id = ? AND last_opened_at < ?`,
		now, string(id), now-5)
}

func (m *Module) SetThreadMode(ctx context.Context, id contract.ThreadID, mode contract.Mode) error {
	if !mode.Valid() {
		return errs.Newf(errs.ErrInvalid, "unknown mode %q", mode)
	}
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET mode = ?, updated_at = ? WHERE id = ?`,
		string(mode), m.deps.Time().Unix(), string(id))
	return db.Classify(err)
}

func (m *Module) SetRunState(ctx context.Context, id contract.ThreadID, state string) error {
	_, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET run_state = ?, updated_at = ? WHERE id = ?`,
		state, m.deps.Time().Unix(), string(id))
	return db.Classify(err)
}
