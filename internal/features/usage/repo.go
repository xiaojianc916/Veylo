package usage

import (
	"context"
	"fmt"
	"time"

	"veylo/internal/base/db"
	"veylo/internal/contract"
)

type DayStat struct {
	Day        string
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
	Calls      int
	Cost       float64
}

type ModelDayStat struct {
	Day    string
	Model  string
	Input  int
	Output int
}

type ThreadDay struct {
	Thread string
	Day    string
}

type Ledger struct {
	Daily      []DayStat
	ModelDays  []ModelDayStat
	ThreadDays []ThreadDay
}

func (m *Module) record(ctx context.Context, r Record) error {
	if r.Turn == "" {
		return fmt.Errorf("usage: record has no turn")
	}
	at := r.At
	if at.IsZero() {
		at = time.Now()
	}
	cost := m.cost(r.Model, r.Usage)
	res, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT OR IGNORE INTO usage_records
		 (thread_id, turn_id, model, status, input_tokens, output_tokens,
		  cache_read, cache_write, cost, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(r.Thread), r.Turn, r.Model, r.Status,
		r.Usage.InputTokens, r.Usage.OutputTokens,
		r.Usage.CacheReadTokens, r.Usage.CacheWriteTokens, cost, at.Unix())
	if err != nil {
		return db.Classify(err)
	}
	inserted, _ := res.RowsAffected()
	if inserted == 0 {
		return nil
	}
	m.mu.Lock()
	m.today = m.today.Add(r.Usage)
	m.hasToday = true
	m.mu.Unlock()
	m.publishToday()
	if m.deps.OnChanged != nil {
		m.deps.OnChanged()
	}
	return nil
}

func (m *Module) cost(model string, u contract.TokenUsage) float64 {
	if m.deps.Prices == nil || model == "" {
		return 0
	}
	pricing, ok := m.deps.Prices.Price(model)
	if !ok {
		return 0
	}
	uncached := u.InputTokens - u.CacheReadTokens - u.CacheWriteTokens
	if uncached < 0 {
		uncached = 0
	}
	return float64(uncached)/1e6*pricing.InputPerMTok +
		float64(u.OutputTokens)/1e6*pricing.OutputPerMTok
}

func (m *Module) Today(ctx context.Context) (contract.TokenUsage, error) {
	var u contract.TokenUsage
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	row := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0),
		        COALESCE(SUM(cache_read),0), COALESCE(SUM(cache_write),0)
		 FROM usage_records WHERE created_at >= ?`, start.Unix())
	if err := row.Scan(&u.InputTokens, &u.OutputTokens, &u.CacheReadTokens, &u.CacheWriteTokens); err != nil {
		return u, db.Classify(err)
	}
	return u, nil
}

func (m *Module) Ledger(ctx context.Context, days int) (Ledger, error) {
	if days <= 0 {
		days = 182
	}
	now := time.Now()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		AddDate(0, 0, -days+1)
	var out Ledger

	rows, err := m.deps.DB.Read().QueryContext(ctx,
		`SELECT strftime('%Y-%m-%d', created_at, 'unixepoch', 'localtime') AS day,
		        SUM(input_tokens), SUM(output_tokens), SUM(cache_read), SUM(cache_write),
		        COUNT(*), SUM(cost)
		 FROM usage_records WHERE created_at >= ?
		 GROUP BY day ORDER BY day`, since.Unix())
	if err != nil {
		return out, db.Classify(err)
	}
	for rows.Next() {
		var d DayStat
		if err := rows.Scan(&d.Day, &d.Input, &d.Output, &d.CacheRead, &d.CacheWrite, &d.Calls, &d.Cost); err != nil {
			rows.Close()
			return out, db.Classify(err)
		}
		out.Daily = append(out.Daily, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, db.Classify(err)
	}

	rows, err = m.deps.DB.Read().QueryContext(ctx,
		`SELECT strftime('%Y-%m-%d', created_at, 'unixepoch', 'localtime') AS day,
		        model, SUM(input_tokens), SUM(output_tokens)
		 FROM usage_records WHERE created_at >= ?
		 GROUP BY day, model ORDER BY day, model`, since.Unix())
	if err != nil {
		return out, db.Classify(err)
	}
	for rows.Next() {
		var d ModelDayStat
		if err := rows.Scan(&d.Day, &d.Model, &d.Input, &d.Output); err != nil {
			rows.Close()
			return out, db.Classify(err)
		}
		out.ModelDays = append(out.ModelDays, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, db.Classify(err)
	}

	rows, err = m.deps.DB.Read().QueryContext(ctx,
		`SELECT DISTINCT thread_id,
		        strftime('%Y-%m-%d', created_at, 'unixepoch', 'localtime') AS day
		 FROM usage_records WHERE created_at >= ?
		 ORDER BY day, thread_id`, since.Unix())
	if err != nil {
		return out, db.Classify(err)
	}
	defer rows.Close()
	for rows.Next() {
		var d ThreadDay
		if err := rows.Scan(&d.Thread, &d.Day); err != nil {
			return out, db.Classify(err)
		}
		out.ThreadDays = append(out.ThreadDays, d)
	}
	return out, db.Classify(rows.Err())
}

func (m *Module) ThreadSummary(ctx context.Context, thread contract.ThreadID) (contract.TokenUsage, int, error) {
	var u contract.TokenUsage
	var calls int
	row := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0),
		        COALESCE(SUM(cache_read),0), COALESCE(SUM(cache_write),0), COUNT(*)
		 FROM usage_records WHERE thread_id = ?`, string(thread))
	if err := row.Scan(&u.InputTokens, &u.OutputTokens, &u.CacheReadTokens, &u.CacheWriteTokens, &calls); err != nil {
		return u, 0, db.Classify(err)
	}
	return u, calls, nil
}
