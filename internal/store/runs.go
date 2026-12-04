package store

import (
	"database/sql"
	"fmt"

	"poietica/internal/domain"
)

const runColumns = `id, thread_id, status, error, steps, input_tokens, output_tokens, started_at, ended_at`

func scanRun(row interface{ Scan(...any) error }) (domain.Run, error) {
	var r domain.Run
	var started, ended int64
	err := row.Scan(&r.ID, &r.ThreadID, &r.Status, &r.Error, &r.Steps,
		&r.Usage.Input, &r.Usage.Output, &started, &ended)
	if err != nil {
		return domain.Run{}, err
	}
	r.StartedAt = fromMillis(started)
	r.EndedAt = fromMillis(ended)
	return r, nil
}

// CreateRun inserts a run row.
func (s *Store) CreateRun(r domain.Run) (domain.Run, error) {
	if r.ID == "" {
		r.ID = domain.NewID("run")
	}
	if r.StartedAt.IsZero() {
		r.StartedAt = domain.Now()
	}
	if r.Status == "" {
		r.Status = domain.RunRunning
	}
	_, err := s.db.Exec(`INSERT INTO runs (`+runColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ThreadID, r.Status, r.Error, r.Steps, r.Usage.Input, r.Usage.Output,
		millis(r.StartedAt), millis(r.EndedAt))
	if err != nil {
		return domain.Run{}, fmt.Errorf("create run: %w", err)
	}
	return r, nil
}

// SetRunStatus updates a run's status.
func (s *Store) SetRunStatus(id string, st domain.RunStatus, errMsg string) error {
	_, err := s.db.Exec(`UPDATE runs SET status=?, error=? WHERE id=?`, st, errMsg, id)
	return err
}

// FinishRun closes a run with its final status and usage.
func (s *Store) FinishRun(id string, st domain.RunStatus, errMsg string, steps int, usage domain.Usage) error {
	_, err := s.db.Exec(`UPDATE runs SET status=?, error=?, steps=?, input_tokens=?, output_tokens=?, ended_at=? WHERE id=?`,
		st, errMsg, steps, usage.Input, usage.Output, millis(domain.Now()), id)
	return err
}

// GetRun returns one run.
func (s *Store) GetRun(id string) (domain.Run, error) {
	r, err := scanRun(s.db.QueryRow(`SELECT `+runColumns+` FROM runs WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return domain.Run{}, ErrNotFound
	}
	return r, err
}

// ListRuns returns the newest runs of a thread.
func (s *Store) ListRuns(threadID string, limit int) ([]domain.Run, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT `+runColumns+` FROM runs WHERE thread_id=?
		ORDER BY started_at DESC LIMIT ?`, threadID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
