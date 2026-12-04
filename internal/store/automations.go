package store

import (
	"database/sql"
	"fmt"
	"time"

	"poietica/internal/domain"
)

const automationColumns = `id, title, prompt, workspace, profile_id, approval_mode, mode,
	enabled, schedule, interval_minutes, daily_time, last_run_at, next_run_at, run_count, created_at`

func scanAutomation(row interface{ Scan(...any) error }) (domain.Automation, error) {
	var a domain.Automation
	var enabled int
	var last, next, created int64
	err := row.Scan(&a.ID, &a.Title, &a.Prompt, &a.Workspace, &a.ProfileID, &a.ApprovalMode, &a.Mode,
		&enabled, &a.Schedule, &a.IntervalMinutes, &a.DailyTime, &last, &next, &a.RunCount, &created)
	if err != nil {
		return domain.Automation{}, err
	}
	a.Enabled = enabled != 0
	a.LastRunAt = fromMillis(last)
	a.NextRunAt = fromMillis(next)
	a.CreatedAt = fromMillis(created)
	return a, nil
}

// CreateAutomation inserts an automation.
func (s *Store) CreateAutomation(a domain.Automation) (domain.Automation, error) {
	if a.ID == "" {
		a.ID = domain.NewID("au")
	}
	if a.Title == "" {
		a.Title = "Automation"
	}
	if !a.ApprovalMode.Valid() {
		a.ApprovalMode = domain.ApprovalBuild
	}
	if !a.Mode.Valid() {
		a.Mode = domain.ModeChat
	}
	if a.Schedule != domain.ScheduleDaily {
		a.Schedule = domain.ScheduleInterval
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = domain.Now()
	}
	_, err := s.db.Exec(`INSERT INTO automations (`+automationColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Title, a.Prompt, a.Workspace, a.ProfileID, a.ApprovalMode, a.Mode, boolInt(a.Enabled),
		a.Schedule, a.IntervalMinutes, a.DailyTime, millis(a.LastRunAt), millis(a.NextRunAt), a.RunCount,
		millis(a.CreatedAt))
	if err != nil {
		return domain.Automation{}, fmt.Errorf("create automation: %w", err)
	}
	return a, nil
}

// UpdateAutomation writes every editable field of a.
func (s *Store) UpdateAutomation(a domain.Automation) error {
	res, err := s.db.Exec(`UPDATE automations SET title=?, prompt=?, workspace=?, profile_id=?,
		approval_mode=?, mode=?, enabled=?, schedule=?, interval_minutes=?, daily_time=?,
		next_run_at=? WHERE id=?`,
		a.Title, a.Prompt, a.Workspace, a.ProfileID, a.ApprovalMode, a.Mode, boolInt(a.Enabled),
		a.Schedule, a.IntervalMinutes, a.DailyTime, millis(a.NextRunAt), a.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetAutomation returns one automation.
func (s *Store) GetAutomation(id string) (domain.Automation, error) {
	a, err := scanAutomation(s.db.QueryRow(`SELECT `+automationColumns+` FROM automations WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return domain.Automation{}, ErrNotFound
	}
	return a, err
}

// ListAutomations returns every automation, oldest first.
func (s *Store) ListAutomations() ([]domain.Automation, error) {
	rows, err := s.db.Query(`SELECT ` + automationColumns + ` FROM automations ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Automation
	for rows.Next() {
		a, err := scanAutomation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAutomation removes one automation.
func (s *Store) DeleteAutomation(id string) error {
	res, err := s.db.Exec(`DELETE FROM automations WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetAutomationEnabled toggles an automation.
func (s *Store) SetAutomationEnabled(id string, enabled bool) error {
	_, err := s.db.Exec(`UPDATE automations SET enabled=? WHERE id=?`, boolInt(enabled), id)
	return err
}

// MarkAutomationRun records a dispatch and its next due time.
func (s *Store) MarkAutomationRun(id string, last, next time.Time) error {
	_, err := s.db.Exec(`UPDATE automations SET last_run_at=?, next_run_at=?, run_count=run_count+1 WHERE id=?`,
		millis(last), millis(next), id)
	return err
}
