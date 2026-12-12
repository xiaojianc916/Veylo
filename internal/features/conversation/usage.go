package conversation

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/session"
	"veylo/internal/base/bus"
	"veylo/internal/base/db"
	"veylo/internal/contract"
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
	sub := sess.Subscribe(session.SubOptions{From: from, Internal: true})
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
				switch event.Type {
				case core.TypeTurnEnded:
					var data core.TurnEndedData
					if json.Unmarshal(event.Payload, &data) != nil {
						continue
					}
					bus.Publish(m.deps.Bus, turnFinished(id, string(event.Turn), data.Status, data.Model, data.Usage, event.At))
				case core.TypeModelUsage:
					// A side call (compaction, a title request) is billed in the
					// same ledger; its synthetic turn key keeps it from colliding
					// with a real turn.
					var data core.ModelUsageData
					if json.Unmarshal(event.Payload, &data) != nil || data.Usage == (core.TokenUsage{}) {
						continue
					}
					bus.Publish(m.deps.Bus, turnFinished(id, sideTurn(event.Seq), "usage", data.Model, data.Usage, event.At))
				}
			}
		}
	}()
}

// UsageEvents returns every finished turn from the event log, for the usage
// module's backfill. It is the only place usage data leaves this module.
func (m *Module) UsageEvents(ctx context.Context) ([]contract.TurnFinished, error) {
	rows, err := m.deps.DB.Read().QueryContext(ctx,
		`SELECT session, turn, seq, at, type, payload FROM session_events
		 WHERE type IN (?, ?) ORDER BY at, seq`,
		string(core.TypeTurnEnded), string(core.TypeModelUsage))
	if err != nil {
		return nil, db.Classify(err)
	}
	defer rows.Close()
	var out []contract.TurnFinished
	for rows.Next() {
		var sessionID, turn, eventType, at, payload string
		var seq uint64
		if err := rows.Scan(&sessionID, &turn, &seq, &at, &eventType, &payload); err != nil {
			return nil, db.Classify(err)
		}
		ts, _ := time.Parse(time.RFC3339Nano, at)
		switch core.SessionEventType(eventType) {
		case core.TypeTurnEnded:
			var data core.TurnEndedData
			if json.Unmarshal([]byte(payload), &data) != nil {
				continue
			}
			out = append(out, turnFinished(contract.ThreadID(sessionID), turn, data.Status, data.Model, data.Usage, ts))
		case core.TypeModelUsage:
			var data core.ModelUsageData
			if json.Unmarshal([]byte(payload), &data) != nil || data.Usage == (core.TokenUsage{}) {
				continue
			}
			out = append(out, turnFinished(contract.ThreadID(sessionID), sideTurn(seq), "usage", data.Model, data.Usage, ts))
		}
	}
	return out, db.Classify(rows.Err())
}

// sideTurn is the synthetic turn key a model.usage record is stored under. It
// shares the (thread, turn) key space without colliding with a real turn.
func sideTurn(seq uint64) string {
	return "side:" + strconv.FormatUint(seq, 10)
}

// turnFinished converts either ledger event into the contract the usage module
// consumes.
func turnFinished(thread contract.ThreadID, turn, status, model string, usage core.TokenUsage, at time.Time) contract.TurnFinished {
	return contract.TurnFinished{
		Thread: thread, Turn: turn, Status: contract.TurnStatus(status),
		Usage: contract.TokenUsage{
			InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
			CacheReadTokens: usage.CacheReadTokens, CacheWriteTokens: usage.CacheWriteTokens,
		},
		Model: model, At: at,
	}
}
