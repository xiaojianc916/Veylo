package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"poietica/internal/features/conversation"
)

// sqlLegacyConversations reads the pre-refactor threads and messages tables
// directly. The store package is gone; the tables stay in the same SQLite
// file, so the import needs only their columns.
type sqlLegacyConversations struct{ a *App }

func (l sqlLegacyConversations) LegacyThreads() ([]conversation.LegacyThread, error) {
	db := l.a.convDB.DB
	ctx := context.Background()
	var exists int
	if err := db.Read().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'threads'`).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, nil
	}
	rows, err := db.Read().QueryContext(ctx,
		`SELECT id, title, workspace, pinned, archived, created_at, updated_at
		 FROM threads WHERE side = 0 ORDER BY updated_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []conversation.LegacyThread
	for rows.Next() {
		var thread conversation.LegacyThread
		var pinned, archived int
		var created, updated int64
		if err := rows.Scan(&thread.ID, &thread.Title, &thread.Workspace,
			&pinned, &archived, &created, &updated); err != nil {
			return nil, err
		}
		thread.Pinned = pinned != 0
		thread.Archived = archived != 0
		thread.CreatedAt = fromMillis(created)
		thread.UpdatedAt = fromMillis(updated)
		thread.Messages, err = l.messages(thread.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, thread)
	}
	return out, rows.Err()
}

func (l sqlLegacyConversations) messages(threadID string) ([]conversation.LegacyMessage, error) {
	rows, err := l.a.convDB.DB.Read().QueryContext(context.Background(),
		`SELECT role, parts, model, created_at FROM messages WHERE thread_id = ? ORDER BY seq`, threadID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		// A thread created before the messages table existed has no rows.
		return nil, nil
	}
	defer rows.Close()
	var out []conversation.LegacyMessage
	for rows.Next() {
		var role, parts, model string
		var created int64
		if err := rows.Scan(&role, &parts, &model, &created); err != nil {
			return nil, err
		}
		message := conversation.LegacyMessage{
			Role: role, Model: model, CreatedAt: fromMillis(created),
		}
		var legacyParts []struct {
			Kind     string `json:"kind"`
			Text     string `json:"text"`
			ToolCall *struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
				Status    string `json:"status"`
				Result    string `json:"result"`
				Error     string `json:"error"`
			} `json:"tool_call"`
			ToolCallID string `json:"tool_call_id"`
			ToolName   string `json:"tool_name"`
		}
		if json.Unmarshal([]byte(parts), &legacyParts) == nil {
			for _, part := range legacyParts {
				lp := conversation.LegacyPart{
					Kind: part.Kind, Text: part.Text, CallID: part.ToolCallID, ToolName: part.ToolName,
				}
				if part.ToolCall != nil {
					lp.Call = &conversation.LegacyToolCall{
						ID: part.ToolCall.ID, Name: part.ToolCall.Name, Arguments: part.ToolCall.Arguments,
						Status: part.ToolCall.Status, Result: part.ToolCall.Result, Error: part.ToolCall.Error,
					}
				}
				message.Parts = append(message.Parts, lp)
			}
		}
		out = append(out, message)
	}
	return out, rows.Err()
}

func fromMillis(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}
