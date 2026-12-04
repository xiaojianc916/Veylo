package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"poietica/internal/domain"
)

func collect(t *testing.T, ch <-chan Event) []Event {
	t.Helper()
	var out []Event
	for ev := range ch {
		if ev.Type == EventError {
			t.Fatalf("stream error: %v", ev.Err)
		}
		out = append(out, ev)
	}
	return out
}

func TestOpenAIStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Error("missing bearer token")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"Hel"}}]}`+"\n\n")
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"lo"}}]}`+"\n\n")
		io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"read_file","arguments":"{\"path\":"}}]}}]}`+"\n\n")
		io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"a.txt\"}"}}]}}]}`+"\n\n")
		io.WriteString(w, `data: {"usage":{"prompt_tokens":12,"completion_tokens":7}}`+"\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	client := &openAIClient{profile: domain.Profile{
		Kind: domain.ProfileOpenAI, BaseURL: server.URL, APIKey: "k", Model: "m", MaxTokens: 100,
	}}
	ch, err := client.Stream(context.Background(), Request{
		System: "you are a test", Messages: []Message{{Role: "user", Content: "hi"}},
		Tools: []ToolSpec{{Name: "read_file", Description: "read"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	events := collect(t, ch)
	var text string
	var usage *domain.Usage
	var start, end bool
	for _, ev := range events {
		switch ev.Type {
		case EventText:
			text += ev.Text
		case EventUsage:
			usage = ev.Usage
		case EventToolCallStart:
			start = strings.EqualFold(ev.Name, "read_file") && ev.ID == "call_1"
		case EventToolCallEnd:
			end = ev.ArgumentsDelta == `{"path":"a.txt"}`
		}
	}
	if text != "Hello" || !start || !end {
		t.Fatalf("text=%q start=%v end=%v events=%+v", text, start, end, events)
	}
	if usage == nil || usage.Input != 12 || usage.Output != 7 {
		t.Fatalf("usage = %+v", usage)
	}
}

func TestAnthropicStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "k" {
			t.Error("missing api key")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":9}}}\n\n")
		io.WriteString(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\"}}\n\n")
		io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hi\"}}\n\n")
		io.WriteString(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		io.WriteString(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_1\",\"name\":\"list_directory\"}}\n\n")
		io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"path\\\":\\\".\\\"}\"}}\n\n")
		io.WriteString(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":1}\n\n")
		io.WriteString(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":5}}\n\n")
		io.WriteString(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer server.Close()

	client := &anthropicClient{profile: domain.Profile{
		Kind: domain.ProfileAnthropic, BaseURL: server.URL, APIKey: "k", Model: "claude", MaxTokens: 100,
	}}
	ch, err := client.Stream(context.Background(), Request{
		System: "sys", Messages: []Message{
			{Role: "user", Content: "hi"},
			{Role: "assistant", Content: "", ToolCalls: []ToolCall{{ID: "toolu_0", Name: "read_file", Arguments: `{"path":"x"}`}}},
			{Role: "tool", ToolCallID: "toolu_0", Content: "ok"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	events := collect(t, ch)
	var text string
	var start, end bool
	var in, out int
	for _, ev := range events {
		switch ev.Type {
		case EventText:
			text += ev.Text
		case EventToolCallStart:
			if ev.Name == "list_directory" && ev.ID == "toolu_1" {
				start = true
			}
		case EventToolCallEnd:
			end = ev.ArgumentsDelta == `{"path":"."}`
		case EventUsage:
			if ev.Usage != nil {
				if ev.Usage.Input > in {
					in = ev.Usage.Input
				}
				if ev.Usage.Output > out {
					out = ev.Usage.Output
				}
			}
		}
	}
	if text != "Hi" || !start || !end {
		t.Fatalf("text=%q start=%v end=%v events=%+v", text, start, end, events)
	}
	if in != 9 || out != 5 {
		t.Fatalf("usage = %d/%d", in, out)
	}
}
