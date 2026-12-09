package openai_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/llm/openai"
)

func TestResponsesStreamAndEncoding(t *testing.T) {
	lines := []string{
		`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"read","arguments":""}}`,
		`data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"path\":\"a\"}"}`,
		`data: {"type":"response.output_item.done","output_index":1,"item":{"type":"reasoning","id":"rs_1","encrypted_content":"cipher"}}`,
		`data: {"type":"response.output_text.delta","delta":"done"}`,
		`data: {"type":"response.completed","response":{"usage":{"input_tokens":10,"output_tokens":4,"input_tokens_details":{"cached_tokens":2}}}}`,
	}
	var body map[string]any
	srv := sseServer(t, lines, &body)
	defer srv.Close()

	history := []core.Message{
		{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "read a"}}},
		{Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartReasoning, Opaque: &core.Opaque{
				Family: core.FamilyOpenAIResponses, Model: "gpt-5", Kind: "reasoning_item",
				Data: json.RawMessage(`{"type":"reasoning","id":"rs_prev"}`),
			}},
			{Kind: core.PartText, Text: "calling"},
			{Kind: core.PartToolCall, Call: &core.ToolCall{ID: "c1", Name: "read", Args: json.RawMessage(`{"path":"a"}`)}},
			{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: "c1", Content: []core.Part{{Kind: core.PartText, Text: "content"}}}},
		}},
	}
	a := openai.NewResponses(openai.Config{BaseURL: srv.URL, APIKey: "k"})
	stream, err := a.Stream(context.Background(), llm.Request{
		Model: "gpt-5", System: "sys", Messages: history, Reasoning: "high",
		Tools: []llm.ToolSchema{{Name: "read", Description: "read", Parameters: json.RawMessage(`{"type":"object"}`)}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer stream.Close()

	calls := llm.NewCalls()
	var text string
	var opaque *core.Opaque
	var usage *core.TokenUsage
	done := false
	for {
		chunk, err := stream.Recv()
		if err != nil {
			break
		}
		switch chunk.Kind {
		case llm.StreamText:
			text += chunk.Text
		case llm.StreamCall:
			calls.Add(*chunk.Call)
		case llm.StreamReasoning:
			if chunk.Opaque != nil {
				opaque = chunk.Opaque
			}
		case llm.StreamUsage:
			usage = chunk.Usage
		case llm.StreamDone:
			done = true
		}
	}
	if !done || usage == nil || usage.InputTokens != 10 || usage.CacheReadTokens != 2 {
		t.Fatalf("done=%v usage=%+v", done, usage)
	}
	if text != "done" {
		t.Fatalf("text = %q", text)
	}
	completed := calls.Complete()
	if len(completed) != 1 || completed[0].Name != "read" || string(completed[0].Args) != `{"path":"a"}` {
		t.Fatalf("calls = %+v", completed)
	}
	if opaque == nil || opaque.Family != core.FamilyOpenAIResponses || opaque.Kind != "reasoning_item" {
		t.Fatalf("opaque = %+v", opaque)
	}

	if body["model"] != "gpt-5" || body["instructions"] != "sys" {
		t.Fatalf("body = %+v", body)
	}
	if r, ok := body["reasoning"].(map[string]any); !ok || r["effort"] != "high" {
		t.Fatalf("reasoning = %v", body["reasoning"])
	}
	input, _ := body["input"].([]any)
	if len(input) != 5 { // user, reasoning replay, assistant text, call, result
		t.Fatalf("input length = %d: %v", len(input), input)
	}
	types := map[string]bool{}
	for _, raw := range input {
		item, _ := raw.(map[string]any)
		if t, _ := item["type"].(string); t != "" {
			types[t] = true
		}
	}
	if !types["reasoning"] || !types["function_call"] || !types["function_call_output"] {
		t.Fatalf("input types = %v", types)
	}
	tools, _ := body["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %v", tools)
	}
	tool, _ := tools[0].(map[string]any)
	if tool["type"] != "function" || tool["name"] != "read" || !strings.Contains(string(mustRaw(tool["parameters"])), "object") {
		t.Fatalf("tool = %v", tool)
	}
}

func mustRaw(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

func TestResponsesEncodesToolResultImage(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, []string{`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":1}}}`}, &body)
	defer srv.Close()
	a := openai.NewResponses(openai.Config{BaseURL: srv.URL, APIKey: "k"})
	history := []core.Message{{
		Role: core.RoleAssistant,
		Parts: []core.Part{
			{Kind: core.PartToolCall, Call: &core.ToolCall{ID: "c1", Name: "read", Args: json.RawMessage(`{}`)}},
			{Kind: core.PartToolResult, Result: &core.ToolResult{
				CallID: "c1",
				Content: []core.Part{
					{Kind: core.PartText, Text: "Read image"},
					{Kind: core.PartImage, BlobHash: "h", MIME: "image/png"},
					{Kind: core.PartFile, BlobHash: "pdf", MIME: "application/pdf", Name: "doc.pdf"},
				},
			}},
		},
	}}
	stream, err := a.Stream(context.Background(), llm.Request{
		Model: "gpt-5", Messages: history,
		Media: func(hash string) ([]byte, error) { return []byte{1, 2, 3}, nil },
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	stream.Close()
	raw, _ := json.Marshal(body["input"])
	if !strings.Contains(string(raw), `"input_image"`) || !strings.Contains(string(raw), "data:image/png;base64,AQID") ||
		!strings.Contains(string(raw), `"input_file"`) {
		t.Fatalf("image not encoded:\n%s", raw)
	}
}
