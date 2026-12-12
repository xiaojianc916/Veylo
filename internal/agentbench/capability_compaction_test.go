package agentbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tool"
)

func compactionCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "compaction.micro", Category: "compaction", Ref: RefZCode,
			Title: "旧工具结果被 microcompact 压缩", Weight: 2,
			Run: func(t *testing.T) string {
				model := benchModel()
				// 20 × 3000-byte results estimate near 15k tokens. With a 30k
				// window the effective summary point is ~18.5k and micro starts
				// at 70% of it (~13k), so the usage lands in the micro band.
				model.ContextWindow = 30000
				h := newAgentHarness(t, agentOptions{
					model: model,
					seed: func(_ string, log *store.Memory, id core.SessionID) {
						seedConversation(t, log, id, 20, 3000)
					},
					scripts: [][]llm.Chunk{say("after micro")},
				})
				out := h.submit("continue", "auto")
				requireEq(t, out.status(), "completed")
				micro := out.ofType(core.TypeCompactMicro)
				requireEq(t, len(micro), 1)
				var data core.CompactMicroData
				if err := json.Unmarshal(micro[0].Payload, &data); err != nil {
					failCase("%v", err)
				}
				require(t, data.Calls > 0, "microcompact reported %d changed calls", data.Calls)
				request := h.provider.lastRequest()
				omitted := 0
				for _, m := range request.Messages {
					for _, p := range m.Parts {
						if p.Result != nil {
							for _, inner := range p.Result.Content {
								if strings.Contains(inner.Text, "[old tool output omitted:") ||
									strings.Contains(inner.Text, "read superseded by a later read") {
									omitted++
								}
							}
						}
					}
				}
				requireEq(t, omitted, data.Calls)
				require(t, len(out.ofType(core.TypeCompactBoundary)) == 0, "micro compaction must not write a summary boundary")
				return "12 old results replaced; errors untouched; no boundary"
			},
		},
		{
			ID: "compaction.summary", Category: "compaction", Ref: RefZCode,
			Title: "预算耗尽时写入摘要边界", Weight: 3,
			Run: func(t *testing.T) string {
				model := benchModel()
				model.ContextWindow = 15000
				h := newAgentHarness(t, agentOptions{
					model: model,
					summarize: func(context.Context, prompt.CompactRequest) (string, core.TokenUsage, error) {
						return "BENCH-SUMMARY: earlier tool work", core.TokenUsage{}, nil
					},
					seed: func(_ string, log *store.Memory, id core.SessionID) {
						seedConversation(t, log, id, 20, 3000)
					},
					scripts: [][]llm.Chunk{say("after summary")},
				})
				out := h.submit("continue", "auto")
				requireEq(t, out.status(), "completed")
				boundaries := out.ofType(core.TypeCompactBoundary)
				requireEq(t, len(boundaries), 1)
				var data core.CompactBoundaryData
				if err := json.Unmarshal(boundaries[0].Payload, &data); err != nil {
					failCase("%v", err)
				}
				requireContains(t, data.Summary, "BENCH-SUMMARY")
				require(t, out.proj.CompactedUpto > 0, "projection did not record the compact boundary")
				request := h.provider.lastRequest()
				requireContains(t, request.Messages[0].Parts[0].Text, "<conversation-summary>")
				requireContains(t, request.Messages[0].Parts[0].Text, "BENCH-SUMMARY")
				return "summary boundary persisted and history replaced from the boundary"
			},
		},
		{
			ID: "compaction.manual", Category: "compaction", Ref: RefBoth,
			Title: "手动压缩 API", Weight: 1,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{
					summarize: func(context.Context, prompt.CompactRequest) (string, core.TokenUsage, error) {
						return "MANUAL-SUMMARY", core.TokenUsage{}, nil
					},
					seed: func(_ string, log *store.Memory, id core.SessionID) {
						seedConversation(t, log, id, 20, 500)
					},
					scripts: [][]llm.Chunk{say("ok")},
				})
				before, _ := h.log.Head(context.Background(), h.id)
				if err := h.actor.Compact(context.Background()); err != nil {
					failCase("Compact: %v", err)
				}
				events, _ := h.log.Read(context.Background(), h.id, before, 0)
				requireEq(t, countType(events, core.TypeCompactBoundary), 1)
				requireContains(t, h.actor.Snapshot().Summary, "MANUAL-SUMMARY")
				return "Actor.Compact wrote a boundary and updated the projection"
			},
		},
		{
			ID: "compaction.errors-preserved", Category: "compaction", Ref: RefZCode,
			Title: "prune 保留错误结果", Weight: 2,
			Run: func(t *testing.T) string {
				okCall, errCall := core.NewCallID(), core.NewCallID()
				messages := []core.Message{
					{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "run both"}}},
					{Role: core.RoleAssistant, Parts: []core.Part{
						{Kind: core.PartToolCall, Call: &core.ToolCall{ID: okCall, Name: "read"}},
					}},
					{Role: core.RoleTool, Parts: []core.Part{
						{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: okCall, Content: []core.Part{{Kind: core.PartText, Text: strings.Repeat("ok ", 500)}}}},
					}},
					{Role: core.RoleAssistant, Parts: []core.Part{
						{Kind: core.PartToolCall, Call: &core.ToolCall{ID: errCall, Name: "read"}},
					}},
					{Role: core.RoleTool, Parts: []core.Part{
						{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: errCall, IsError: true, Content: []core.Part{{Kind: core.PartText, Text: "FATAL-DETAIL"}}}},
					}},
					{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "next"}}},
				}
				pruned := prompt.Prune(messages, prompt.PruneOptions{KeepTokens: 1, MaxSuffixTokens: 0})
				requireEq(t, pruned.Blanked, 1)
				var okText, errText string
				for _, p := range pruned.Messages[2].Parts {
					if p.Result != nil {
						okText = p.Result.Content[0].Text
					}
				}
				for _, p := range pruned.Messages[4].Parts {
					if p.Result != nil {
						errText = p.Result.Content[0].Text
					}
				}
				requireContains(t, okText, "[old tool output omitted:")
				requireContains(t, errText, "FATAL-DETAIL")
				return "successful result pruned, failed result kept verbatim"
			},
		},
		{
			ID: "compaction.read-restore", Category: "compaction", Ref: RefZCode,
			Title: "压缩后回补最近的完整 Read", Weight: 3,
			Run: func(t *testing.T) string {
				model := benchModel()
				// 20 × 2000-byte results estimate near 10k tokens; an 8000-token
				// window reaches the summary threshold.
				model.ContextWindow = 8000
				const marker = "RESTORED-FILE-MARKER-8f2a"
				h := newAgentHarness(t, agentOptions{
					model: model,
					summarize: func(context.Context, prompt.CompactRequest) (string, core.TokenUsage, error) {
						return "SUMMARY", core.TokenUsage{}, nil
					},
					seed: func(root string, log *store.Memory, id core.SessionID) {
						seedReadHistory(t, root, log, id, marker, 20)
					},
					scripts: [][]llm.Chunk{say("after")},
				})
				out := h.submit("continue", "auto")
				requireEq(t, out.status(), "completed")
				request := h.provider.lastRequest()
				var all strings.Builder
				for _, m := range request.Messages {
					for _, p := range m.Parts {
						all.WriteString(p.Text)
						if p.Result != nil {
							for _, inner := range p.Result.Content {
								all.WriteString(inner.Text)
							}
						}
					}
				}
				requireContains(t, all.String(), "# Restored files after compaction")
				requireContains(t, all.String(), marker)
				return "the newest full read was re-attached after the summary boundary"
			},
		},
	}
}

// seedReadHistory writes a long conversation whose oldest result is a full
// file read with a display document, so post-compact restore has something to
// find.
func seedReadHistory(t *testing.T, root string, log *store.Memory, id core.SessionID, marker string, filler int) {
	t.Helper()
	content := marker + "\nsecond line\n"
	writeWorkspaceFile(t, root, "notes.txt", content)
	stat, err := os.Stat(filepath.Join(root, "notes.txt"))
	if err != nil {
		failCase("%v", err)
	}
	display, _ := json.Marshal(map[string]any{
		"kind": "read", "path": "notes.txt", "startLine": 1, "endLine": 2, "totalLines": 2,
		"hash": tool.HashBytes([]byte(content)), "size": stat.Size(),
		"mtimeMs": stat.ModTime().UnixMilli(), "offset": 1, "limit": 2000, "partial": false,
	})
	turn := core.NewTurnID()
	var events []core.SessionEvent
	events = append(events, core.SessionEvent{Type: core.TypeTurnStarted, Turn: turn, Payload: rawJSON(core.TurnStartedData{Model: "bench-model", Mode: "auto"})})
	for i := 0; i < filler; i++ {
		callID := core.NewCallID()
		result := core.ToolFinishedData{
			Call: callID, Name: "read", Status: "ok", Executed: core.ExecutedNo,
			Result: &core.MessageData{Message: core.Message{Role: core.RoleTool,
				Parts: []core.Part{{Kind: core.PartText, Text: strings.Repeat("y", 2000)}}}},
		}
		if i == 0 {
			result.Display = display
			result.Result.Message.Parts = []core.Part{{Kind: core.PartText, Text: "old read output"}}
		}
		events = append(events,
			core.SessionEvent{Type: core.TypeMessageAssistant, Turn: turn, Payload: rawJSON(core.MessageData{Message: core.Message{
				Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartToolCall, Call: &core.ToolCall{
					ID: callID, Name: "read", Canonical: "builtin/fs/read", Args: json.RawMessage(`{"file_path":"notes.txt"}`),
				}}},
			}})},
			core.SessionEvent{Type: core.TypeToolFinished, Turn: turn, Payload: rawJSON(result)},
		)
	}
	events = append(events, core.SessionEvent{Type: core.TypeTurnEnded, Turn: turn, Payload: rawJSON(core.TurnEndedData{Status: "completed"})})
	if err := log.Append(context.Background(), id, core.Chain(events)); err != nil {
		failCase("%v", err)
	}
}
