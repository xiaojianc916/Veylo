package anthropic_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/llm/anthropic"
)

func sseServer(t *testing.T, lines []string, capture *map[string]any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if capture != nil {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			*capture = body
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for _, line := range lines {
			_, _ = io.WriteString(w, line+"\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
}

func thinkingAndToolStream() []string {
	return []string{
		`event: message_start` + "\n" + `data: {"type":"message_start","message":{"usage":{"input_tokens":12}}}`,
		`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"step by step"}}`,
		`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-123"}}`,
		`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":0}`,
		`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hello"}}`,
		`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":1}`,
		`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"read"}}`,
		`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"a\"}"}}`,
		`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":2}`,
		`event: message_delta` + "\n" + `data: {"type":"message_delta","usage":{"output_tokens":7}}`,
		`event: message_stop` + "\n" + `data: {"type":"message_stop"}`,
	}
}

func TestAnthropicStreamWithThinking(t *testing.T) {
	srv := sseServer(t, thinkingAndToolStream(), nil)
	defer srv.Close()
	a := anthropic.New(anthropic.Config{BaseURL: srv.URL, APIKey: "k"})
	s, err := a.Stream(context.Background(), llm.Request{
		Model: "claude", MaxTokens: 1000,
		Messages: []core.Message{{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "hi"}}}},
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer s.Close()

	calls := llm.NewCalls()
	var text, reasoning string
	var opaque *core.Opaque
	var inputUsage, outputUsage int
	for {
		chunk, err := s.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		switch chunk.Kind {
		case llm.StreamText:
			text += chunk.Text
		case llm.StreamReasoning:
			reasoning += chunk.Text
			if chunk.Opaque != nil {
				opaque = chunk.Opaque
			}
		case llm.StreamCall:
			calls.Add(*chunk.Call)
		case llm.StreamUsage:
			if chunk.Usage.InputTokens > 0 {
				inputUsage += chunk.Usage.InputTokens
			}
			if chunk.Usage.OutputTokens > 0 {
				outputUsage += chunk.Usage.OutputTokens
			}
		}
	}
	if text != "Hello" || reasoning != "step by step" {
		t.Fatalf("text=%q reasoning=%q", text, reasoning)
	}
	if opaque == nil || opaque.Kind != "thinking" {
		t.Fatalf("opaque = %+v", opaque)
	}
	if !strings.Contains(string(opaque.Data), "sig-123") || !strings.Contains(string(opaque.Data), "step by step") {
		t.Fatalf("opaque data = %s", opaque.Data)
	}
	if inputUsage != 12 || outputUsage != 7 {
		t.Fatalf("usage = %d/%d", inputUsage, outputUsage)
	}
	got := calls.Complete()
	if len(got) != 1 || got[0].Name != "read" || string(got[0].Args) != `{"path":"a"}` {
		t.Fatalf("calls = %+v", got)
	}
}

func TestThinkingBlockIsReplayedVerbatim(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, []string{`data: {"type":"message_stop"}`}, &body)
	defer srv.Close()

	opaque := &core.Opaque{
		Family: core.FamilyAnthropic, Model: "claude", Kind: "thinking",
		Data: json.RawMessage(`{"type":"thinking","thinking":"why","signature":"sig-9"}`),
	}
	call := core.ToolCall{ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{"path":"a"}`)}
	result := core.ToolResult{CallID: call.ID, Content: []core.Part{{Kind: core.PartText, Text: "ok"}}}
	messages := []core.Message{
		{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "go"}}},
		{Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartReasoning, Opaque: opaque},
			{Kind: core.PartText, Text: "I will read it."},
			{Kind: core.PartToolCall, Call: &call},
			{Kind: core.PartToolResult, Result: &result},
		}},
	}
	a := anthropic.New(anthropic.Config{BaseURL: srv.URL})
	s, err := a.Stream(context.Background(), llm.Request{Model: "claude", MaxTokens: 1000, Messages: messages})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	s.Close()

	msgs, _ := body["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages = %+v", msgs)
	}
	assistant, _ := msgs[1].(map[string]any)
	blocks, _ := assistant["content"].([]any)
	if len(blocks) < 3 {
		t.Fatalf("assistant blocks = %+v", blocks)
	}
	first, _ := blocks[0].(map[string]any)
	if first["type"] != "thinking" || first["signature"] != "sig-9" || first["thinking"] != "why" {
		t.Fatalf("thinking block changed: %+v", first)
	}
	last, _ := blocks[len(blocks)-1].(map[string]any)
	if last["type"] != "tool_use" || last["name"] != "read" {
		t.Fatalf("tool block = %+v", last)
	}
	// The tool result must be in a following user message with a matching id.
	user, _ := msgs[2].(map[string]any)
	results, _ := user["content"].([]any)
	if len(results) != 1 {
		t.Fatalf("results = %+v", user)
	}
	res, _ := results[0].(map[string]any)
	if res["type"] != "tool_result" || res["content"] != "ok" {
		t.Fatalf("tool_result = %+v", res)
	}
}

func TestOpaqueNotReplayedToAnotherModel(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, []string{`data: {"type":"message_stop"}`}, &body)
	defer srv.Close()
	opaque := &core.Opaque{
		Family: core.FamilyAnthropic, Model: "claude-old", Kind: "thinking",
		Data: json.RawMessage(`{"type":"thinking","thinking":"why","signature":"sig"}`),
	}
	a := anthropic.New(anthropic.Config{BaseURL: srv.URL})
	s, _ := a.Stream(context.Background(), llm.Request{
		Model: "claude-new", MaxTokens: 100,
		Messages: []core.Message{{Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartReasoning, Opaque: opaque},
			{Kind: core.PartText, Text: "hi"},
		}}},
	})
	s.Close()
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), "sig") {
		t.Fatalf("foreign thinking block replayed: %s", raw)
	}
}

func TestReasoningAddsThinkingBudget(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, []string{`data: {"type":"message_stop"}`}, &body)
	defer srv.Close()
	a := anthropic.New(anthropic.Config{BaseURL: srv.URL})
	s, _ := a.Stream(context.Background(), llm.Request{Model: "m", MaxTokens: 2000, Reasoning: "high"})
	s.Close()
	thinking, ok := body["thinking"].(map[string]any)
	if !ok || thinking["type"] != "enabled" {
		t.Fatalf("thinking = %+v", body["thinking"])
	}
	if _, ok := body["temperature"]; ok {
		t.Fatal("temperature sent with thinking enabled")
	}
}

func TestAnthropicAuthErrorIsFatal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad key", http.StatusUnauthorized)
	}))
	defer srv.Close()
	a := anthropic.New(anthropic.Config{BaseURL: srv.URL})
	_, err := a.Stream(context.Background(), llm.Request{Model: "m"})
	if err == nil || llm.Retryable(err) {
		t.Fatalf("401 = %v", err)
	}
}

func TestAnthropicEncodesImageAndCache(t *testing.T) {
	capture := map[string]any{}
	srv := sseServer(t, []string{`event: message_stop` + "\n" + `data: {"type":"message_stop"}`}, &capture)
	defer srv.Close()
	a := anthropic.New(anthropic.Config{BaseURL: srv.URL, APIKey: "k"})
	req := llm.Request{
		Model: "claude", MaxTokens: 1024, System: "sys", Cache: true,
		Tools: []llm.ToolSchema{{Name: "read", Description: "r", Parameters: json.RawMessage(`{"type":"object"}`)}},
		Messages: []core.Message{{
			Role: core.RoleAssistant,
			Parts: []core.Part{
				{Kind: core.PartToolCall, Call: &core.ToolCall{ID: "c1", Name: "read", Args: json.RawMessage(`{}`)}},
				{Kind: core.PartToolResult, Result: &core.ToolResult{
					CallID: "c1",
					Content: []core.Part{
						{Kind: core.PartText, Text: "Read image"},
						{Kind: core.PartImage, BlobHash: "hash", MIME: "image/png"},
						{Kind: core.PartFile, BlobHash: "pdfhash", MIME: "application/pdf", Name: "doc.pdf"},
					},
				}},
			},
		}},
		Media: func(hash string) ([]byte, error) { return []byte{1, 2, 3}, nil },
	}
	s, err := a.Stream(context.Background(), req)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	s.Close()
	raw, _ := json.Marshal(capture)
	if !strings.Contains(string(raw), `"data":"AQID"`) || !strings.Contains(string(raw), "image/png") {
		t.Fatalf("image not encoded:\n%s", raw)
	}
	if !strings.Contains(string(raw), `"type":"document"`) {
		t.Fatalf("pdf document not encoded:\n%s", raw)
	}
	if !strings.Contains(string(raw), "cache_control") {
		t.Fatalf("cache control missing:\n%s", raw)
	}
}
