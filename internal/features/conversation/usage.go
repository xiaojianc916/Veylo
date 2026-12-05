package conversation

import (
	"context"
	"encoding/json"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/session"
	"poietica/internal/base/bus"
	"poietica/internal/base/db"
	"poietica/internal/contract"
)

// watchTurnEvents publishes a TurnFinished for every turn that ends on a
// session. It subscribes at the current head, so a replayed log does not emit
// duplicates; usage backfills history through UsageEvents instead.
func (m *Module) watchTurnEvents(id contract.ThreadID, sess Session) {
	if m.deps.Bus == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	if old := m.watchers[id]; old != nil {
		old()
	}
	m.watchers[id] = cancel
	m.mu.Unlock()

	from := sess.Seq()
	sub := sess.Subscribe(session.SubOptions{From: from})
	if sub == nil {
		return
	}
	go func() {
		defer sub.Close()
		for {
			batch, err := sub.Next(ctx)
			if err != nil {
				return
			}
			for _, event := range batch.Events {
				if event.Type != core.TypeTurnEnded {
					continue
				}
				var data core.TurnEndedData
				if json.Unmarshal(event.Payload, &data) != nil {
					continue
				}
				usage := contract.TokenUsage{
					InputTokens: data.Usage.InputTokens, OutputTokens: data.Usage.OutputTokens,
					CacheReadTokens: data.Usage.CacheReadTokens, CacheWriteTokens: data.Usage.CacheWriteTokens,
				}
				bus.Publish(m.deps.Bus, contract.TurnFinished{
					Thread: id, Turn: string(event.Turn), Status: contract.TurnStatus(data.Status),
					Usage: usage, Model: data.Model, At: event.At,
				})
			}
		}
	}()
}

// UsageEvents returns every finished turn from the event log, for the usage
// module's backfill. It is the only place usage data leaves this module.
func (m *Module) UsageEvents(ctx context.Context) ([]contract.TurnFinished, error) {
	rows, err := m.deps.DB.Read().QueryContext(ctx,
		`SELECT session, turn, at, payload FROM agent_session_events
		 WHERE type = ? ORDER BY at`, string(core.TypeTurnEnded))
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []contract.TurnFinished
	for rows.Next() {
		var sessionID, turn, at, payload string
		if err := rows.Scan(&sessionID, &turn, &at, &payload); err != nil {
			return nil, db.Classify(err)
		}
		var data core.TurnEndedData
		if json.Unmarshal([]byte(payload), &data) != nil {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, at)
		out = append(out, contract.TurnFinished{
			Thread: contract.ThreadID(sessionID), Turn: turn,
			Status: contract.TurnStatus(data.Status),
			Usage: contract.TokenUsage{
				InputTokens: data.Usage.InputTokens, OutputTokens: data.Usage.OutputTokens,
				CacheReadTokens: data.Usage.CacheReadTokens, CacheWriteTokens: data.Usage.CacheWriteTokens,
			},
			Model: data.Model, At: ts,
		})
	}
	return out, db.Classify(rows.Err())
}
