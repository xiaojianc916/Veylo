package conversation

import (
	"context"

	"veylo/internal/agent/session"
	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/contract"
	"veylo/internal/kit/errs"
)

func (m *Module) SetPinned(ctx context.Context, id contract.ThreadID, pinned bool) error {
	return m.setFlag(ctx, id, "pinned", pinned)
}

func (m *Module) SetArchived(ctx context.Context, id contract.ThreadID, archived bool) error {
	return m.setFlag(ctx, id, "archived", archived)
}

func (m *Module) setFlag(ctx context.Context, id contract.ThreadID, column string, value bool) error {
	// column is a package constant at both call sites, never user input.
	res, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET `+column+` = ?, updated_at = ? WHERE id = ?`,
		boolInt(value), m.deps.Time().Unix(), string(id))
	if err != nil {
		return db.Classify(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Newf(errs.ErrNotFound, "thread %s", id)
	}
	return nil
}

// Fork copies a thread up to atSeq (0 means the head) into a new thread. The
// copy is independent; later turns do not affect the source.
func (m *Module) Fork(ctx context.Context, id contract.ThreadID, atSeq uint64, title string) (contract.ThreadID, error) {
	src, err := m.Session(ctx, id)
	if err != nil {
		return "", err
	}
	if head := src.Seq(); atSeq == 0 || atSeq > head {
		atSeq = head
	}
	forked, err := src.Fork(ctx, atSeq)
	if err != nil {
		return "", err
	}
	return m.adoptFork(ctx, id, forked, title)
}

// ForkTurn copies a thread through the turn that userMsg opened, so the new
// thread keeps that question and answer and continues from there.
func (m *Module) ForkTurn(ctx context.Context, id contract.ThreadID, userMsg, title string) (contract.ThreadID, error) {
	src, err := m.Session(ctx, id)
	if err != nil {
		return "", err
	}
	forked, err := src.ForkTurn(ctx, userMsg)
	if err != nil {
		return "", err
	}
	return m.adoptFork(ctx, id, forked, title)
}

// adoptFork gives a forked session a thread row that mirrors the source's
// workspace and mode, copies the session's permission rules and publishes the
// new thread.
func (m *Module) adoptFork(ctx context.Context, id contract.ThreadID, forked *session.Actor, title string) (contract.ThreadID, error) {
	defer forked.Close()
	newID := contract.ThreadID(forked.ID())
	if title == "" {
		thread, err := m.Thread(ctx, id)
		if err != nil {
			return "", err
		}
		title = thread.Title + " (fork)"
	}
	if _, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO threads
		 (id, title, workspace, folder, pinned, archived, unread, mode, headless, run_state, created_at, updated_at)
		 SELECT ?, ?, workspace, folder, 0, 0, 0, mode, headless, 'idle', ?, ? FROM threads WHERE id = ?`,
		string(newID), title, m.deps.Time().Unix(), m.deps.Time().Unix(), string(id)); err != nil {
		// The copied log has no thread to belong to; drop it.
		_ = NewEventLog(m.deps.DB).Delete(ctx, forked.ID())
		return "", db.Classify(err)
	}
	if err := NewRuleStore(m.deps.DB).copySessionRules(ctx, string(id), string(newID)); err != nil {
		return "", err
	}
	if m.deps.Bus != nil {
		// A fork is a new thread; consumers refresh their lists.
		bus.Publish(m.deps.Bus, contract.ThreadCreated{Thread: newID, At: m.deps.Time()})
	}
	return newID, nil
}

// SetWorkspace changes the workspace a thread's next turns use.
func (m *Module) SetWorkspace(ctx context.Context, id contract.ThreadID, workspace string) error {
	res, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE threads SET workspace = ?, updated_at = ? WHERE id = ?`,
		workspace, m.deps.Time().Unix(), string(id))
	if err != nil {
		return db.Classify(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Newf(errs.ErrNotFound, "thread %s", id)
	}
	return nil
}
