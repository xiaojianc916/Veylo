package openai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/llm/openai"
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

func TestOpenAIStream(t *testing.T) {
	lines := []string{
		`data: {"choices":[{"delta":{"reasoning_content":"thinking"}}]}`,
		`data: {"choices":[{"delta":{"content":"Hello"}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"t1","function":{"name":"read","arguments":"{\"pa"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"th\":\"a\"}"}}]}}]}`,
		`data: {"usage":{"prompt_tokens":10,"completion_tokens":4}}`,
		`data: [DONE]`,
	}
	srv := sseServer(t, lines, nil)
	defer srv.Close()

	a := openai.New(openai.Config{BaseURL: srv.URL, APIKey: "k"})
	s, err := a.Stream(context.Background(), llm.Request{Model: "m", Messages: []core.Message{{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "hi"}}}}})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer s.Close()

	calls := llm.NewCalls()
	var text, reasoning string
	var usage *core.TokenUsage
	done := false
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
		case llm.StreamCall:
			calls.Add(*chunk.Call)
		case llm.StreamUsage:
			usage = chunk.Usage
		case llm.StreamDone:
			done = true
		}
	}
	if text != "Hello" || reasoning != "thinking" {
		t.Fatalf("text=%q reasoning=%q", text, reasoning)
	}
	got := calls.Complete()
	if len(got) != 1 || got[0].Name != "read" || string(got[0].Args) != `{"path":"a"}` {
		t.Fatalf("calls = %+v", got)
	}
	if usage == nil || usage.InputTokens != 10 || usage.OutputTokens != 4 {
		t.Fatalf("usage = %+v", usage)
	}
	if !done {
		t.Fatal("no done chunk")
	}
}

func TestOpenAIRequestEncoding(t *testing.T) {
	var body map[string]any
	srv := sseServer(t, []string{`data: [DONE]`}, &body)
	defer srv.Close()

	call := core.ToolCall{ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{"path":"a"}`)}
	result := core.ToolResult{CallID: call.ID, Content: []core.Part{{Kind: core.PartText, Text: "content"}}}
	msgs := []core.Message{
		{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "hi"}}},
		{Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartToolCall, Call: &call},
			{Kind: core.PartToolResult, Result: &result},
		}},
	}
	a := openai.New(openai.Config{BaseURL: srv.URL})
	s, err := a.Stream(context.Background(), llm.Request{Model: "m", System: "sys", Messages: msgs, MaxTokens: 100, Reasoning: "high"})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	s.Close()

	if body["model"] != "m" || body["max_tokens"] != float64(100) {
		t.Fatalf("body = %+v", body)
	}
	if body["reasoning_effort"] != "high" {
		t.Fatalf("reasoning_effort = %v", body["reasoning_effort"])
	}
	messages, _ := body["messages"].([]any)
	if len(messages) != 4 {
		t.Fatalf("messages = %+v", messages)
	}
	first, _ := messages[0].(map[string]any)
	if first["role"] != "system" || first["content"] != "sys" {
		t.Fatalf("system = %+v", first)
	}
	assistant, _ := messages[2].(map[string]any)
	calls, _ := assistant["tool_calls"].([]any)
	if len(calls) != 1 {
		t.Fatalf("tool_calls = %+v", assistant)
	}
	tool, _ := messages[3].(map[string]any)
	if tool["role"] != "tool" || tool["content"] != "content" {
		t.Fatalf("tool message = %+v", tool)
	}
}

func TestOpenAIErrorIsRetryableWhenServerFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "overloaded", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	a := openai.New(openai.Config{BaseURL: srv.URL})
	_, err := a.Stream(context.Background(), llm.Request{Model: "m"})
	if err == nil {
		t.Fatal("no error for a 503")
	}
	if !llm.Retryable(err) {
		t.Fatalf("503 classified as not retryable: %v", err)
	}
}

func TestOpenAIErrorKeepsTheProviderSentence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"every account is cooling down","type":"invalid_request_error","code":"all_accounts_resting"}}`))
	}))
	defer srv.Close()
	a := openai.New(openai.Config{BaseURL: srv.URL})
	_, err := a.Stream(context.Background(), llm.Request{Model: "m"})
	var api *llm.APIError
	if !errors.As(err, &api) {
		t.Fatalf("429 = %v", err)
	}
	if api.Code != "all_accounts_resting" || api.Message != "every account is cooling down" {
		t.Fatalf("api error = %+v", api)
	}
}

func TestOpenAIAuthErrorIsFatal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad key", http.StatusUnauthorized)
	}))
	defer srv.Close()
	a := openai.New(openai.Config{BaseURL: srv.URL})
	_, err := a.Stream(context.Background(), llm.Request{Model: "m"})
	if err == nil || llm.Retryable(err) {
		t.Fatalf("401 = %v", err)
	}
}

func TestOpenAIEncodesToolResultImage(t *testing.T) {
	capture := map[string]any{}
	srv := sseServer(t, []string{`data: [DONE]`}, &capture)
	defer srv.Close()
	a := openai.New(openai.Config{BaseURL: srv.URL, APIKey: "k"})
	req := llm.Request{
		Model: "m", System: "sys", Cache: true,
		Messages: []core.Message{{
			Role: core.RoleAssistant,
			Parts: []core.Part{
				{Kind: core.PartToolCall, Call: &core.ToolCall{ID: "c1", Name: "read", Args: json.RawMessage(`{}`)}},
				{Kind: core.PartToolResult, Result: &core.ToolResult{
					CallID: "c1",
					Content: []core.Part{
						{Kind: core.PartText, Text: "Read image"},
						{Kind: core.PartImage, BlobHash: "hash", MIME: "image/png"},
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
	raw, _ := json.Marshal(capture["messages"])
	if !strings.Contains(string(raw), "data:image/png;base64,AQID") {
		t.Fatalf("image not encoded:\n%s", raw)
	}
}
