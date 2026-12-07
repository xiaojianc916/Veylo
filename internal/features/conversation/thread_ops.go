package conversation

import (
	"context"

	"veylo/internal/agent/core"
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

// Fork copies a thread and its event log up to atSeq (0 means the head) into a
// new thread. The copy is independent; later turns do not affect the source.
func (m *Module) Fork(ctx context.Context, id contract.ThreadID, atSeq uint64, title string) (contract.ThreadID, error) {
	src, err := m.Session(ctx, id)
	if err != nil {
		return "", err
	}
	head := src.Seq()
	if atSeq == 0 || atSeq > head {
		atSeq = head
	}
	if title == "" {
		thread, err := m.Thread(ctx, id)
		if err != nil {
			return "", err
		}
		title = thread.Title + " (fork)"
	}
	newID := contract.NewThreadID()
	if _, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO threads
		 (id, title, workspace, folder, pinned, archived, unread, mode, headless, run_state, created_at, updated_at)
		 SELECT ?, ?, workspace, folder, 0, 0, 0, mode, headless, 'idle', ?, ? FROM threads WHERE id = ?`,
		string(newID), title, m.deps.Time().Unix(), m.deps.Time().Unix(), string(id)); err != nil {
		return "", db.Classify(err)
	}
	events, err := NewEventLog(m.deps.DB).Read(ctx, core.SessionID(id), 0, int(atSeq))
	if err != nil {
		return "", err
	}
	out := make([]core.SessionEvent, 0, len(events)+1)
	for _, event := range events {
		event.Session = core.SessionID(newID)
		event.Seq = uint64(len(out) + 1)
		out = append(out, event)
	}
	out = append(out, core.SessionEvent{
		Session: core.SessionID(newID), Type: core.TypeSessionForked, V: 1,
		Seq: uint64(len(out) + 1), At: m.deps.Time(),
		Payload: encode(core.SessionForkedData{From: core.SessionID(id), AtSeq: atSeq}),
	})
	if err := NewEventLog(m.deps.DB).Append(ctx, core.SessionID(newID), out); err != nil {
		_, _ = m.deps.DB.Write().ExecContext(ctx, `DELETE FROM threads WHERE id = ?`, string(newID))
		return "", err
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
