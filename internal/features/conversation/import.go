package conversation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"poietica/internal/agent/core"
	"poietica/internal/base/bus"
	"poietica/internal/base/db"
	"poietica/internal/contract"
	"poietica/internal/kit/errs"
)

// LegacyThread is one pre-refactor conversation offered for import.
type LegacyThread struct {
	ID        string
	Title     string
	Workspace string
	Pinned    bool
	Archived  bool
	CreatedAt time.Time
	UpdatedAt time.Time
	Messages  []LegacyMessage
}

// LegacyMessage is one stored legacy message.
type LegacyMessage struct {
	Role      string
	Parts     []LegacyPart
	Model     string
	CreatedAt time.Time
}

// LegacyPart is one piece of a legacy message.
type LegacyPart struct {
	Kind     string
	Text     string
	Call     *LegacyToolCall
	CallID   string
	ToolName string
}

// LegacyToolCall is a legacy tool call with its embedded result.
type LegacyToolCall struct {
	ID        string
	Name      string
	Arguments string
	Status    string
	Result    string
	Error     string
}

// LegacySource reads the old store. The composition root implements it; it is
// removed together with the legacy database after the import.
type LegacySource interface {
	LegacyThreads() ([]LegacyThread, error)
}

// ImportLegacy copies old threads and messages into the new thread table and
// event log. It runs once; the marker makes later starts cheap.
func (m *Module) ImportLegacy(ctx context.Context, source LegacySource) (int, error) {
	if source == nil {
		return 0, nil
	}
	var done int
	if err := m.deps.DB.Read().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM conv_imports WHERE name = 'legacy_threads'`).Scan(&done); err != nil {
		return 0, db.Classify(err)
	}
	if done > 0 {
		return 0, nil
	}
	threads, err := source.LegacyThreads()
	if err != nil {
		return 0, err
	}
	imported := 0
	for _, legacy := range threads {
		if strings.TrimSpace(legacy.ID) == "" {
			continue
		}
		if _, err := m.Thread(ctx, contract.ThreadID(legacy.ID)); err == nil {
			continue
		}
		if err := m.importThread(ctx, legacy); err != nil {
			return imported, err
		}
		imported++
	}
	if _, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO conv_imports (name, imported_at) VALUES ('legacy_threads', ?)`,
		time.Now().Unix()); err != nil {
		return imported, db.Classify(err)
	}
	return imported, nil
}

func (m *Module) importThread(ctx context.Context, legacy LegacyThread) error {
	now := legacy.UpdatedAt
	if now.IsZero() {
		now = time.Now()
	}
	created := legacy.CreatedAt
	if created.IsZero() {
		created = now
	}
	if _, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO conv_threads
		 (id, title, workspace, folder, pinned, archived, unread, mode, headless, run_state, created_at, updated_at)
		 VALUES (?, ?, ?, '', ?, ?, 0, 'ask', 0, 'idle', ?, ?)`,
		legacy.ID, legacy.Title, legacy.Workspace, boolInt(legacy.Pinned), boolInt(legacy.Archived),
		created.Unix(), now.Unix()); err != nil {
		return db.Classify(err)
	}
	events := []core.SessionEvent{{
		Session: core.SessionID(legacy.ID), Type: core.TypeSessionCreated, V: 1, At: created,
		Payload: encode(core.SessionCreatedData{
			Thread: legacy.ID, Workspace: legacy.Workspace, Origin: "migration",
		}),
	}}
	for i, message := range legacy.Messages {
		msg := coreMessage(message, legacy.ID, i)
		kind := core.TypeMessageAssistant
		if message.Role == "user" {
			kind = core.TypeMessageUser
		}
		events = append(events, core.SessionEvent{
			Session: core.SessionID(legacy.ID), Type: kind, V: 1,
			Turn: core.TurnID(fmt.Sprintf("legacy-%s-%d", legacy.ID, i)),
			At:   message.CreatedAt, Payload: encode(core.MessageData{Message: msg}),
		})
	}
	for i := range events {
		events[i].Seq = uint64(i + 1)
	}
	log := NewEventLog(m.deps.DB)
	if err := log.Append(ctx, core.SessionID(legacy.ID), events); err != nil {
		_, _ = m.deps.DB.Write().ExecContext(ctx, `DELETE FROM conv_threads WHERE id = ?`, legacy.ID)
		return err
	}
	return nil
}

func coreMessage(message LegacyMessage, threadID string, index int) core.Message {
	msg := core.Message{
		ID:        fmt.Sprintf("legacy-%s-%d", threadID, index),
		Model:     message.Model,
		CreatedAt: message.CreatedAt,
	}
	switch message.Role {
	case "user":
		msg.Role = core.RoleUser
	case "tool":
		msg.Role = core.RoleTool
	case "system":
		msg.Role = core.RoleSystem
	default:
		msg.Role = core.RoleAssistant
	}
	for _, part := range message.Parts {
		switch part.Kind {
		case "text":
			if part.Text != "" {
				msg.Parts = append(msg.Parts, core.Part{Kind: core.PartText, Text: part.Text})
			}
		case "reasoning":
			if part.Text != "" {
				msg.Parts = append(msg.Parts, core.Part{Kind: core.PartReasoning, Text: part.Text})
			}
		case "tool_call":
			if part.Call == nil {
				continue
			}
			call := part.Call
			args := json.RawMessage(call.Arguments)
			if len(args) == 0 || !json.Valid(args) {
				args = json.RawMessage(`{}`)
			}
			msg.Parts = append(msg.Parts, core.Part{
				Kind: core.PartToolCall,
				Call: &core.ToolCall{ID: core.CallID(call.ID), Name: call.Name, Args: args},
			})
			if call.Result != "" || call.Error != "" {
				content := call.Result
				if content == "" {
					content = call.Error
				}
				msg.Parts = append(msg.Parts, core.Part{
					Kind: core.PartToolResult,
					Result: &core.ToolResult{
						CallID:  core.CallID(call.ID),
						Content: []core.Part{{Kind: core.PartText, Text: content}},
						IsError: call.Status == "error" || call.Status == "denied" || call.Error != "",
					},
				})
			}
		case "tool_result":
			if part.CallID == "" {
				continue
			}
			msg.Parts = append(msg.Parts, core.Part{
				Kind: core.PartToolResult,
				Result: &core.ToolResult{
					CallID:  core.CallID(part.CallID),
					Content: []core.Part{{Kind: core.PartText, Text: part.Text}},
				},
			})
		case "error":
			if part.Text != "" {
				msg.Parts = append(msg.Parts, core.Part{Kind: core.PartText, Text: part.Text})
			}
		}
	}
	if len(msg.Parts) == 0 {
		msg.Parts = []core.Part{{Kind: core.PartText, Text: ""}}
	}
	return msg
}

// SetPinned sets a thread's pin flag.
func (m *Module) SetPinned(ctx context.Context, id contract.ThreadID, pinned bool) error {
	return m.setFlag(ctx, id, "pinned", pinned)
}

// SetArchived sets a thread's archive flag.
func (m *Module) SetArchived(ctx context.Context, id contract.ThreadID, archived bool) error {
	return m.setFlag(ctx, id, "archived", archived)
}

func (m *Module) setFlag(ctx context.Context, id contract.ThreadID, column string, value bool) error {
	// column is a package constant at both call sites, never user input.
	res, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE conv_threads SET `+column+` = ?, updated_at = ? WHERE id = ?`,
		boolInt(value), m.deps.Time().Unix(), string(id))
	if err != nil {
		return db.Classify(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Newf(errs.ErrNotFound, "thread %s", id)
	}
	return nil
}

// Fork copies a thread and its event log up to atSeq (0 means the head) into a
// new thread. The copy is independent; later turns do not affect the source.
func (m *Module) Fork(ctx context.Context, id contract.ThreadID, atSeq uint64, title string) (contract.ThreadID, error) {
	src, err := m.Session(ctx, id)
	if err != nil {
		return "", err
	}
	head := src.Seq()
	if atSeq == 0 || atSeq > head {
		atSeq = head
	}
	if title == "" {
		thread, err := m.Thread(ctx, id)
		if err != nil {
			return "", err
		}
		title = thread.Title + " (fork)"
	}
	newID := contract.NewThreadID()
	if _, err := m.deps.DB.Write().ExecContext(ctx,
		`INSERT INTO conv_threads
		 (id, title, workspace, folder, pinned, archived, unread, mode, headless, run_state, created_at, updated_at)
		 SELECT ?, ?, workspace, folder, 0, 0, 0, mode, headless, 'idle', ?, ? FROM conv_threads WHERE id = ?`,
		string(newID), title, m.deps.Time().Unix(), m.deps.Time().Unix(), string(id)); err != nil {
		return "", db.Classify(err)
	}
	events, err := NewEventLog(m.deps.DB).Read(ctx, core.SessionID(id), 0, int(atSeq))
	if err != nil {
		return "", err
	}
	out := make([]core.SessionEvent, 0, len(events)+1)
	for _, event := range events {
		event.Session = core.SessionID(newID)
		event.Seq = uint64(len(out) + 1)
		out = append(out, event)
	}
	out = append(out, core.SessionEvent{
		Session: core.SessionID(newID), Type: core.TypeSessionForked, V: 1,
		Seq: uint64(len(out) + 1), At: m.deps.Time(),
		Payload: encode(core.SessionForkedData{From: core.SessionID(id), AtSeq: atSeq}),
	})
	if err := NewEventLog(m.deps.DB).Append(ctx, core.SessionID(newID), out); err != nil {
		_, _ = m.deps.DB.Write().ExecContext(ctx, `DELETE FROM conv_threads WHERE id = ?`, string(newID))
		return "", err
	}
	if m.deps.Bus != nil {
		// A fork is a new thread; consumers refresh their lists.
		bus.Publish(m.deps.Bus, contract.ThreadCreated{Thread: newID, At: m.deps.Time()})
	}
	return newID, nil
}

// SetWorkspace changes the workspace a thread's next turns use.
func (m *Module) SetWorkspace(ctx context.Context, id contract.ThreadID, workspace string) error {
	res, err := m.deps.DB.Write().ExecContext(ctx,
		`UPDATE conv_threads SET workspace = ?, updated_at = ? WHERE id = ?`,
		workspace, m.deps.Time().Unix(), string(id))
	if err != nil {
		return db.Classify(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Newf(errs.ErrNotFound, "thread %s", id)
	}
	return nil
}
