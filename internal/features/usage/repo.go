package usage

import (
	"context"
	"fmt"
	"time"

	"poietica/internal/base/db"
	"poietica/internal/contract"
)

// DayStat is one local day's totals.
type DayStat struct {
	Day        string
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
	Calls      int
	Cost       float64
}

// ModelStat is one model's totals.
type ModelStat struct {
	Model  string
	Input  int
	Output int
	Calls  int
	Cost   float64
}

// Summary is the usage page's data.
type Summary struct {
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
	Calls      int
	Cost       float64
	ByDay      []DayStat
	ByModel    []ModelStat
}

// record stores one turn idempotently and updates the cached today total.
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
	if m.deps.OnChanged != nil {
		m.deps.OnChanged()
	}
	return nil
}

// cost prices one turn with the injected price source.
func (m *Module) cost(model string, u contract.TokenUsage) float64 {
	if m.deps.Prices == nil || model == "" {
		return 0
	}
	pricing, ok := m.deps.Prices.Price(model)
	if !ok {
		return 0
	}
	return float64(u.InputTokens)/1e6*pricing.InputPerMTok +
		float64(u.OutputTokens)/1e6*pricing.OutputPerMTok
}

// Today returns the totals since local midnight.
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

// Summary aggregates the last days of usage, by day and by model.
func (m *Module) Summary(ctx context.Context, days int) (Summary, error) {
	if days <= 0 {
		days = 30
	}
	now := time.Now()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		AddDate(0, 0, -days+1)
	var out Summary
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
		out.Input += d.Input
		out.Output += d.Output
		out.CacheRead += d.CacheRead
		out.CacheWrite += d.CacheWrite
		out.Calls += d.Calls
		out.Cost += d.Cost
		out.ByDay = append(out.ByDay, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, db.Classify(err)
	}

	rows, err = m.deps.DB.Read().QueryContext(ctx,
		`SELECT model, SUM(input_tokens), SUM(output_tokens), COUNT(*), SUM(cost)
		 FROM usage_records WHERE created_at >= ?
		 GROUP BY model ORDER BY SUM(input_tokens + output_tokens) DESC`, since.Unix())
	if err != nil {
		return out, db.Classify(err)
	}
	defer rows.Close()
	for rows.Next() {
		var d ModelStat
		if err := rows.Scan(&d.Model, &d.Input, &d.Output, &d.Calls, &d.Cost); err != nil {
			return out, db.Classify(err)
		}
		out.ByModel = append(out.ByModel, d)
	}
	return out, db.Classify(rows.Err())
}

// ThreadSummary returns one thread's totals.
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
