package store

import (
	"fmt"
	"time"

	"poietica/internal/domain"
)

// RecordUsage stores one model call's token counts.
func (s *Store) RecordUsage(u domain.UsageRecord) error {
	if u.ID == "" {
		u.ID = domain.NewID("us")
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = domain.Now()
	}
	_, err := s.db.Exec(`INSERT INTO usage (id, thread_id, run_id, profile_id, model,
		input_tokens, output_tokens, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.ThreadID, u.RunID, u.ProfileID, u.Model, u.Usage.Input, u.Usage.Output,
		millis(u.CreatedAt))
	return err
}

// SummarizeUsage aggregates the last days of usage.
func (s *Store) SummarizeUsage(days int) (domain.UsageSummary, error) {
	if days <= 0 {
		days = 30
	}
	since := time.Now().AddDate(0, 0, -days+1).Truncate(24 * time.Hour)
	var out domain.UsageSummary
	rows, err := s.db.Query(`SELECT strftime('%Y-%m-%d', created_at/1000, 'unixepoch', 'localtime') AS day,
		SUM(input_tokens), SUM(output_tokens), COUNT(*) FROM usage WHERE created_at>=?
		GROUP BY day ORDER BY day`, millis(since))
	if err != nil {
		return out, fmt.Errorf("summarize usage: %w", err)
	}
	for rows.Next() {
		var d domain.UsageDay
		if err := rows.Scan(&d.Day, &d.Input, &d.Output, &d.ModelCalls); err != nil {
			rows.Close()
			return out, err
		}
		out.Input += d.Input
		out.Output += d.Output
		out.ModelCalls += d.ModelCalls
		out.ByDay = append(out.ByDay, d)
	}
	rows.Close()
	rows, err = s.db.Query(`SELECT model, SUM(input_tokens), SUM(output_tokens), COUNT(*)
		FROM usage WHERE created_at>=? GROUP BY model ORDER BY SUM(input_tokens+output_tokens) DESC`, millis(since))
	if err != nil {
		return out, fmt.Errorf("summarize usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var d domain.UsageDay
		if err := rows.Scan(&d.Day, &d.Input, &d.Output, &d.ModelCalls); err != nil {
			return out, err
		}
		out.ByModel = append(out.ByModel, d)
	}
	return out, rows.Err()
}

// LegacyUsage returns every usage row for the one-time import into the usage
// feature. It is removed with the rest of the legacy store.
func (s *Store) LegacyUsage() ([]domain.UsageRecord, error) {
	rows, err := s.db.Query(`SELECT id, thread_id, run_id, profile_id, model,
		input_tokens, output_tokens, created_at FROM usage ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.UsageRecord
	for rows.Next() {
		var u domain.UsageRecord
		var created int64
		if err := rows.Scan(&u.ID, &u.ThreadID, &u.RunID, &u.ProfileID, &u.Model,
			&u.Usage.Input, &u.Usage.Output, &created); err != nil {
			return nil, err
		}
		u.CreatedAt = time.Unix(0, created*int64(time.Millisecond))
		out = append(out, u)
	}
	return out, rows.Err()
}
