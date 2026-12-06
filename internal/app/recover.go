package app

import (
	"context"
	"encoding/json"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/agent/session"
	"poietica/internal/features/conversation"
)

// recoverChildren repairs child sessions whose parent log says they started
// but never finished. The app runs it once at startup, before any window can
// open a session. Child repair is the same recovery the actor does for a root
// session; the parent gets a subagent.finished event so the next startup does
// not repeat the scan.
func (a *App) recoverChildren(ctx context.Context) {
	if a.convDB == nil || a.conv == nil {
		return
	}
	log := conversation.NewEventLog(a.convDB.DB)
	spawned, err := a.subagentEvents(ctx, core.TypeSubagentSpawned)
	if err != nil {
		a.logger.Warn("recover subagents", "err", err)
		return
	}
	finished, err := a.subagentEvents(ctx, core.TypeSubagentFinished)
	if err != nil {
		a.logger.Warn("recover subagents", "err", err)
		return
	}
	done := map[core.SessionID]bool{}
	for _, ev := range finished {
		var data core.SubagentFinishedData
		if json.Unmarshal(ev.payload, &data) == nil && data.Child != "" {
			done[data.Child] = true
		}
	}
	for _, ev := range spawned {
		var data core.SubagentSpawnedData
		if json.Unmarshal(ev.payload, &data) != nil || data.Child == "" || done[data.Child] {
			continue
		}
		actor, err := session.NewActor(ctx, session.ActorDeps{
			Log:       log,
			Snapshots: conversation.NewSnapshots(a.convDB.DB),
			Drafts:    conversation.NewDrafts(a.convDB.DB),
		}, data.Child)
		if err != nil {
			a.logger.Warn("recover subagent", "child", data.Child, "err", err)
			continue
		}
		actor.Close()
		payload, _ := json.Marshal(core.SubagentFinishedData{Child: data.Child, Status: "interrupted"})
		a.appendDirect(ctx, log, ev.parent, core.SessionEvent{
			Type: core.TypeSubagentFinished, Payload: payload,
		})
	}
}

// subagentEvent is one row of the parent logs.
type subagentEvent struct {
	parent  core.SessionID
	payload json.RawMessage
}

// subagentEvents reads every event of one type across all sessions. Startup
// recovery runs before sessions are open, so a scan is cheaper than opening
// each parent.
func (a *App) subagentEvents(ctx context.Context, typ core.SessionEventType) ([]subagentEvent, error) {
	rows, err := a.convDB.DB.Read().QueryContext(ctx,
		`SELECT session, payload FROM session_events WHERE type = ? ORDER BY session, seq`, string(typ))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []subagentEvent
	for rows.Next() {
		var sessionID string
		var payload []byte
		if err := rows.Scan(&sessionID, &payload); err != nil {
			return nil, err
		}
		out = append(out, subagentEvent{parent: core.SessionID(sessionID), payload: payload})
	}
	return out, rows.Err()
}

// appendDirect appends one event to a log that no actor owns yet, assigning
// the next sequence from the log tail.
func (a *App) appendDirect(ctx context.Context, log *conversation.EventLog, sessionID core.SessionID, event core.SessionEvent) {
	if sessionID == "" {
		return
	}
	events, err := log.Read(ctx, sessionID, 0, 0)
	if err != nil {
		a.logger.Warn("recover subagent: read parent", "err", err)
		return
	}
	var seq uint64
	if len(events) > 0 {
		seq = events[len(events)-1].Seq
	}
	event.Session = sessionID
	event.Seq = seq + 1
	event.At = time.Now()
	if err := log.Append(ctx, sessionID, []core.SessionEvent{event}); err != nil {
		a.logger.Warn("recover subagent: write parent", "err", err)
	}
}
