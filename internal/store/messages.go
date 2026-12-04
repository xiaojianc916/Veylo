package store

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"poietica/internal/domain"
)

const messageColumns = `id, thread_id, seq, role, parts, status, model,
	input_tokens, output_tokens, created_at`

func scanMessage(row interface{ Scan(...any) error }) (domain.Message, error) {
	var m domain.Message
	var parts string
	var created int64
	err := row.Scan(&m.ID, &m.ThreadID, &m.Seq, &m.Role, &parts, &m.Status, &m.Model,
		&m.Usage.Input, &m.Usage.Output, &created)
	if err != nil {
		return domain.Message{}, err
	}
	if err := json.Unmarshal([]byte(parts), &m.Parts); err != nil {
		return domain.Message{}, fmt.Errorf("decode message parts: %w", err)
	}
	m.CreatedAt = fromMillis(created)
	return m, nil
}

func decodeParts(raw string) []domain.Part {
	var parts []domain.Part
	_ = json.Unmarshal([]byte(raw), &parts)
	return parts
}

// AppendMessage stores m at the end of its thread and returns it with its
// sequence number set.
func (s *Store) AppendMessage(m domain.Message) (domain.Message, error) {
	if m.ID == "" {
		m.ID = domain.NewID("ms")
	}
	if m.Status == "" {
		m.Status = domain.MessageComplete
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = domain.Now()
	}
	raw, err := json.Marshal(m.Parts)
	if err != nil {
		return domain.Message{}, fmt.Errorf("encode message: %w", err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return domain.Message{}, err
	}
	defer tx.Rollback()
	var maxSeq sql.NullInt64
	if err := tx.QueryRow(`SELECT MAX(seq) FROM messages WHERE thread_id=?`, m.ThreadID).Scan(&maxSeq); err != nil {
		return domain.Message{}, err
	}
	m.Seq = maxSeq.Int64 + 1
	if _, err := tx.Exec(`INSERT INTO messages (`+messageColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ThreadID, m.Seq, m.Role, string(raw), m.Status, m.Model,
		m.Usage.Input, m.Usage.Output, millis(m.CreatedAt)); err != nil {
		return domain.Message{}, fmt.Errorf("append message: %w", err)
	}
	preview := ""
	if m.Role == domain.RoleUser || m.Role == domain.RoleAssistant {
		preview = domain.Preview(m.Text())
	}
	if err := s.touchThread(tx, m.ThreadID, preview, m.CreatedAt); err != nil {
		return domain.Message{}, fmt.Errorf("append message: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return domain.Message{}, err
	}
	return m, nil
}

// UpdateMessage rewrites a message's parts, status, model and usage.
func (s *Store) UpdateMessage(m domain.Message) error {
	raw, err := json.Marshal(m.Parts)
	if err != nil {
		return fmt.Errorf("encode message: %w", err)
	}
	res, err := s.db.Exec(`UPDATE messages SET parts=?, status=?, model=?,
		input_tokens=?, output_tokens=? WHERE id=?`,
		string(raw), m.Status, m.Model, m.Usage.Input, m.Usage.Output, m.ID)
	if err != nil {
		return fmt.Errorf("update message: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetMessage returns one message.
func (s *Store) GetMessage(id string) (domain.Message, error) {
	m, err := scanMessage(s.db.QueryRow(`SELECT `+messageColumns+` FROM messages WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return domain.Message{}, ErrNotFound
	}
	if err != nil {
		return domain.Message{}, fmt.Errorf("get message: %w", err)
	}
	return m, nil
}

// ListMessages returns a thread's messages in order.
func (s *Store) ListMessages(threadID string) ([]domain.Message, error) {
	rows, err := s.db.Query(`SELECT `+messageColumns+` FROM messages WHERE thread_id=? ORDER BY seq`, threadID)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()
	var out []domain.Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// LastMessage returns the newest message of a thread.
func (s *Store) LastMessage(threadID string) (domain.Message, error) {
	m, err := scanMessage(s.db.QueryRow(`SELECT `+messageColumns+` FROM messages
		WHERE thread_id=? ORDER BY seq DESC LIMIT 1`, threadID))
	if err == sql.ErrNoRows {
		return domain.Message{}, ErrNotFound
	}
	if err != nil {
		return domain.Message{}, err
	}
	return m, nil
}

// DeleteMessagesFrom removes messages after seq (exclusive) and refreshes the
// thread's summary.
func (s *Store) DeleteMessagesFrom(threadID string, seq int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM messages WHERE thread_id=? AND seq>?`, threadID, seq); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM messages WHERE thread_id=?`, threadID).Scan(&count); err != nil {
		return err
	}
	preview := ""
	var parts string
	err = tx.QueryRow(`SELECT parts FROM messages WHERE thread_id=? ORDER BY seq DESC LIMIT 1`, threadID).Scan(&parts)
	if err == nil {
		for _, p := range decodeParts(parts) {
			if p.Kind == domain.PartText && p.Text != "" {
				preview = domain.Preview(p.Text)
				break
			}
		}
	} else if err != sql.ErrNoRows {
		return err
	}
	if _, err := tx.Exec(`UPDATE threads SET message_count=?, preview=? WHERE id=?`, count, preview, threadID); err != nil {
		return err
	}
	return tx.Commit()
}
