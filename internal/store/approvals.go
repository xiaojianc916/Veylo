package store

import (
	"database/sql"
	"fmt"

	"poietica/internal/domain"
)

const approvalColumns = `id, run_id, thread_id, tool_call_id, tool_name, arguments, safety,
	status, note, created_at, resolved_at`

func scanApproval(row interface{ Scan(...any) error }) (domain.Approval, error) {
	var a domain.Approval
	var created, resolved int64
	err := row.Scan(&a.ID, &a.RunID, &a.ThreadID, &a.ToolCallID, &a.ToolName, &a.Arguments,
		&a.Safety, &a.Status, &a.Note, &created, &resolved)
	if err != nil {
		return domain.Approval{}, err
	}
	a.CreatedAt = fromMillis(created)
	a.ResolvedAt = fromMillis(resolved)
	return a, nil
}

// CreateApproval stores a pending permission request.
func (s *Store) CreateApproval(a domain.Approval) (domain.Approval, error) {
	if a.ID == "" {
		a.ID = domain.NewID("ap")
	}
	if a.Status == "" {
		a.Status = domain.ApprovalPending
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = domain.Now()
	}
	_, err := s.db.Exec(`INSERT INTO approvals (`+approvalColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.RunID, a.ThreadID, a.ToolCallID, a.ToolName, a.Arguments, a.Safety,
		a.Status, a.Note, millis(a.CreatedAt), millis(a.ResolvedAt))
	if err != nil {
		return domain.Approval{}, fmt.Errorf("create approval: %w", err)
	}
	return a, nil
}

// GetApproval returns one approval.
func (s *Store) GetApproval(id string) (domain.Approval, error) {
	a, err := scanApproval(s.db.QueryRow(`SELECT `+approvalColumns+` FROM approvals WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return domain.Approval{}, ErrNotFound
	}
	if err != nil {
		return domain.Approval{}, err
	}
	return a, nil
}

// PendingApprovals returns a thread's pending approvals, oldest first.
func (s *Store) PendingApprovals(threadID string) ([]domain.Approval, error) {
	rows, err := s.db.Query(`SELECT `+approvalColumns+` FROM approvals
		WHERE thread_id=? AND status=? ORDER BY created_at`, threadID, domain.ApprovalPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Approval
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// RecentApprovals returns the latest permission decisions across threads,
// newest first.
func (s *Store) RecentApprovals(limit int) ([]domain.Approval, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT `+approvalColumns+` FROM approvals
		ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Approval
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ResolveApproval records the user's decision.
func (s *Store) ResolveApproval(id string, st domain.ApprovalStatus, note string) error {
	if st == domain.ApprovalPending {
		return fmt.Errorf("resolve approval: %q is not a resolution", st)
	}
	_, err := s.db.Exec(`UPDATE approvals SET status=?, note=?, resolved_at=? WHERE id=?`,
		st, note, millis(domain.Now()), id)
	return err
}

// ExpireApprovals expires every pending approval of a run.
func (s *Store) ExpireApprovals(runID string) error {
	_, err := s.db.Exec(`UPDATE approvals SET status=?, resolved_at=? WHERE run_id=? AND status=?`,
		domain.ApprovalExpired, millis(domain.Now()), runID, domain.ApprovalPending)
	return err
}
