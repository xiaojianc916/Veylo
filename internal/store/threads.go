package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"poietica/internal/domain"
)

const threadColumns = `id, title, workspace, profile_id, approval_mode, mode, effort, goal,
	pinned, archived, side, parent_id, created_at, updated_at, message_count, preview`

func scanThread(row interface{ Scan(...any) error }) (domain.Thread, error) {
	var t domain.Thread
	var pinned, archived, side int
	var created, updated int64
	err := row.Scan(&t.ID, &t.Title, &t.Workspace, &t.ProfileID, &t.ApprovalMode, &t.Mode, &t.Effort, &t.Goal,
		&pinned, &archived, &side, &t.ParentID, &created, &updated, &t.MessageCount, &t.Preview)
	if err != nil {
		return domain.Thread{}, err
	}
	t.Pinned = pinned != 0
	t.Archived = archived != 0
	t.Side = side != 0
	t.CreatedAt = fromMillis(created)
	t.UpdatedAt = fromMillis(updated)
	return t, nil
}

// CreateThread inserts t, filling defaults.
func (s *Store) CreateThread(t domain.Thread) (domain.Thread, error) {
	if t.ID == "" {
		t.ID = domain.NewID("th")
	}
	if t.Title == "" {
		t.Title = "New thread"
	}
	if !t.ApprovalMode.Valid() {
		t.ApprovalMode = domain.ApprovalBuild
	}
	if !t.Mode.Valid() {
		t.Mode = domain.ModeChat
	}
	now := domain.Now()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = t.CreatedAt
	}
	_, err := s.db.Exec(`INSERT INTO threads (id, title, workspace, profile_id, approval_mode, mode, effort, goal,
		pinned, archived, side, parent_id, created_at, updated_at, message_count, preview)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, '')`,
		t.ID, t.Title, t.Workspace, t.ProfileID, t.ApprovalMode, t.Mode, t.Effort, t.Goal,
		boolInt(t.Pinned), boolInt(t.Archived), boolInt(t.Side), t.ParentID,
		millis(t.CreatedAt), millis(t.UpdatedAt))
	if err != nil {
		return domain.Thread{}, fmt.Errorf("create thread: %w", err)
	}
	return t, nil
}

// GetThread returns one thread.
func (s *Store) GetThread(id string) (domain.Thread, error) {
	t, err := scanThread(s.db.QueryRow(`SELECT `+threadColumns+` FROM threads WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return domain.Thread{}, ErrNotFound
	}
	if err != nil {
		return domain.Thread{}, fmt.Errorf("get thread: %w", err)
	}
	return t, nil
}

// ListThreads returns threads matching f, pinned first, then most recently
// updated.
func (s *Store) ListThreads(f domain.ThreadFilter) ([]domain.Thread, error) {
	var where []string
	var args []any
	switch {
	case f.OnlyArchived:
		where = append(where, "archived = 1")
	case !f.IncludeArchived:
		where = append(where, "archived = 0")
	}
	if f.Workspace != "" {
		where = append(where, "workspace = ?")
		args = append(args, f.Workspace)
	}
	if !f.IncludeSide {
		where = append(where, "side = 0")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where = append(where, "(title LIKE ? OR preview LIKE ? OR workspace LIKE ? OR EXISTS "+
			"(SELECT 1 FROM messages m WHERE m.thread_id = threads.id AND m.parts LIKE ?))")
		args = append(args, like, like, like, like)
	}
	q := `SELECT ` + threadColumns + ` FROM threads`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY pinned DESC, updated_at DESC"
	if f.Limit > 0 {
		q += " LIMIT ?"
		args = append(args, f.Limit)
	} else {
		q += " LIMIT 500"
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("list threads: %w", err)
	}
	defer rows.Close()
	var out []domain.Thread
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, fmt.Errorf("list threads: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// UpdateThread writes the editable fields of t.
func (s *Store) UpdateThread(t domain.Thread) error {
	if !t.ApprovalMode.Valid() {
		t.ApprovalMode = domain.ApprovalBuild
	}
	if !t.Mode.Valid() {
		t.Mode = domain.ModeChat
	}
	res, err := s.db.Exec(`UPDATE threads SET title=?, workspace=?, profile_id=?, approval_mode=?, mode=?, effort=?, goal=?,
		pinned=?, archived=?, side=?, updated_at=? WHERE id=?`,
		t.Title, t.Workspace, t.ProfileID, t.ApprovalMode, t.Mode, t.Effort, t.Goal,
		boolInt(t.Pinned), boolInt(t.Archived), boolInt(t.Side), millis(domain.Now()), t.ID)
	if err != nil {
		return fmt.Errorf("update thread: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetThreadArchived archives or restores a thread.
func (s *Store) SetThreadArchived(id string, archived bool) error {
	res, err := s.db.Exec(`UPDATE threads SET archived=?, updated_at=? WHERE id=?`,
		boolInt(archived), millis(domain.Now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetThreadPinned pins or unpins a thread.
func (s *Store) SetThreadPinned(id string, pinned bool) error {
	res, err := s.db.Exec(`UPDATE threads SET pinned=?, updated_at=? WHERE id=?`,
		boolInt(pinned), millis(domain.Now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteThread removes a thread and its messages (cascade), and the side
// conversations that belonged to it. Runtime-owned rows keyed by session id
// are removed explicitly because they have no foreign key to threads.
func (s *Store) DeleteThread(id string) error {
	for _, q := range []string{
		`DELETE FROM session_events WHERE session_id IN (SELECT id FROM threads WHERE parent_id=? AND side=1)`,
		`DELETE FROM session_checkpoints WHERE session_id IN (SELECT id FROM threads WHERE parent_id=? AND side=1)`,
		`DELETE FROM runtime_tasks WHERE parent_thread IN (SELECT id FROM threads WHERE parent_id=? AND side=1)`,
	} {
		if _, err := s.db.Exec(q, id); err != nil {
			return fmt.Errorf("delete side thread runtime rows: %w", err)
		}
	}
	if _, err := s.db.Exec(`DELETE FROM threads WHERE parent_id=? AND side=1`, id); err != nil {
		return fmt.Errorf("delete side threads: %w", err)
	}
	for _, q := range []string{
		`DELETE FROM session_events WHERE session_id=?`,
		`DELETE FROM session_checkpoints WHERE session_id=?`,
		`DELETE FROM runtime_tasks WHERE parent_thread=?`,
	} {
		if _, err := s.db.Exec(q, id); err != nil {
			return fmt.Errorf("delete thread runtime rows: %w", err)
		}
	}
	res, err := s.db.Exec(`DELETE FROM threads WHERE id=?`, id)
	if err != nil {
		return fmt.Errorf("delete thread: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// touchThread updates a thread's summary after a message was appended.
func (s *Store) touchThread(tx execer, id, preview string, at time.Time) error {
	_, err := tx.Exec(`UPDATE threads SET updated_at=?, message_count=message_count+1,
		preview=CASE WHEN ?<>'' THEN ? ELSE preview END WHERE id=?`,
		millis(at), preview, preview, id)
	return err
}

// ForkThread copies the thread and its messages up to seq (inclusive) into a
// new thread. A seq of 0 copies every message. The source is not modified.
func (s *Store) ForkThread(sourceID string, upToSeq int64, title string) (domain.Thread, error) {
	src, err := s.GetThread(sourceID)
	if err != nil {
		return domain.Thread{}, err
	}
	if title == "" {
		title = src.Title + " (fork)"
	}
	now := domain.Now()
	id := domain.NewID("th")
	tx, err := s.db.Begin()
	if err != nil {
		return domain.Thread{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO threads (id, title, workspace, profile_id, approval_mode, mode, effort, goal,
		pinned, archived, parent_id, created_at, updated_at, message_count, preview)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, ?, 0, '')`,
		id, title, src.Workspace, src.ProfileID, src.ApprovalMode, src.Mode, src.Effort, src.Goal,
		src.ID, millis(now), millis(now)); err != nil {
		return domain.Thread{}, fmt.Errorf("fork thread: %w", err)
	}
	limit := upToSeq
	if limit <= 0 {
		limit = 1 << 62
	}
	rows, err := tx.Query(`SELECT role, parts, status, model, input_tokens, output_tokens, created_at
		FROM messages WHERE thread_id=? AND seq<=? ORDER BY seq`, sourceID, limit)
	if err != nil {
		return domain.Thread{}, fmt.Errorf("fork messages: %w", err)
	}
	type srcMsg struct {
		role, parts, status, model string
		in, out                    int
		created                    int64
	}
	var msgs []srcMsg
	for rows.Next() {
		var m srcMsg
		if err := rows.Scan(&m.role, &m.parts, &m.status, &m.model, &m.in, &m.out, &m.created); err != nil {
			rows.Close()
			return domain.Thread{}, err
		}
		msgs = append(msgs, m)
	}
	rows.Close()
	var seq int64
	var preview string
	for _, m := range msgs {
		seq++
		if _, err := tx.Exec(`INSERT INTO messages (id, thread_id, seq, role, parts, status, model,
			input_tokens, output_tokens, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			domain.NewID("ms"), id, seq, m.role, m.parts, m.status, m.model, m.in, m.out, m.created); err != nil {
			return domain.Thread{}, err
		}
		if m.role == string(domain.RoleUser) && preview == "" {
			for _, p := range decodeParts(m.parts) {
				if p.Kind == domain.PartText && p.Text != "" {
					preview = domain.Preview(p.Text)
					break
				}
			}
		}
	}
	if _, err := tx.Exec(`UPDATE threads SET message_count=?, preview=? WHERE id=?`, seq, preview, id); err != nil {
		return domain.Thread{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Thread{}, err
	}
	return s.GetThread(id)
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}
