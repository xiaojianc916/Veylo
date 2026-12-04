package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"poietica/internal/domain"
)

type anthropicClient struct {
	profile domain.Profile
}

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	Temperature float64            `json:"temperature,omitempty"`
	System      string             `json:"system,omitempty"`
	Messages    []anthropicMessage `json:"messages"`
	Tools       []anthropicTool    `json:"tools,omitempty"`
	Stream      bool               `json:"stream"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content []any  `json:"content"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

func (c *anthropicClient) Stream(ctx context.Context, req Request) (<-chan Event, error) {
	body := anthropicRequest{
		Model:       firstNonEmpty(req.Model, c.profile.Model),
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		System:      req.System,
		Stream:      true,
	}
	if body.MaxTokens <= 0 {
		body.MaxTokens = c.profile.MaxTokens
	}
	if body.MaxTokens <= 0 {
		body.MaxTokens = 4096
	}
	body.Messages = anthropicMessages(req.Messages)
	for _, t := range req.Tools {
		schema := t.Parameters
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		body.Tools = append(body.Tools, anthropicTool{Name: t.Name, Description: t.Description, InputSchema: schema})
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := anthropicURL(c.profile.BaseURL)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", c.profile.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("Accept", "text/event-stream")

	client := &http.Client{Timeout: 0}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		resp.Body.Close()
		return nil, &HTTPError{Status: resp.StatusCode, Body: strings.TrimSpace(string(msg))}
	}
	ch := make(chan Event, 64)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		readAnthropicStream(ctx, resp.Body, ch)
	}()
	return ch, nil
}

func anthropicURL(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	switch {
	case strings.HasSuffix(base, "/messages"):
		return base
	case strings.HasSuffix(base, "/v1"):
		return base + "/messages"
	default:
		return base + "/v1/messages"
	}
}

func anthropicMessages(in []Message) []anthropicMessage {
	var out []anthropicMessage
	add := func(role string, content []any) {
		if len(content) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, content...)
			return
		}
		out = append(out, anthropicMessage{Role: role, Content: content})
	}
	for _, m := range in {
		switch m.Role {
		case "user":
			add("user", []any{map[string]any{"type": "text", "text": m.Content}})
		case "assistant":
			var blocks []any
			if strings.TrimSpace(m.Content) != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Content})
			}
			for _, tc := range m.ToolCalls {
				var input any = map[string]any{}
				if strings.TrimSpace(tc.Arguments) != "" {
					if err := json.Unmarshal([]byte(tc.Arguments), &input); err != nil {
						input = map[string]any{}
					}
				}
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Name,
					"input": input,
				})
			}
			add("assistant", blocks)
		case "tool":
			add("user", []any{map[string]any{
				"type":        "tool_result",
				"tool_use_id": m.ToolCallID,
				"content":     m.Content,
			}})
		}
	}
	return out
}

func readAnthropicStream(ctx context.Context, body io.Reader, ch chan<- Event) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	type pending struct {
		id, name string
		args     strings.Builder
	}
	calls := map[int]*pending{}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		var ev struct {
			Type  string `json:"type"`
			Index int    `json:"index"`
			Block struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
			Message struct {
				Usage struct {
					InputTokens int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Usage struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			send(ctx, ch, Event{Type: EventError, Err: fmt.Errorf("decode stream: %w", err)})
			return
		}
		switch ev.Type {
		case "message_start":
			if ev.Message.Usage.InputTokens > 0 {
				send(ctx, ch, Event{Type: EventUsage, Usage: &domain.Usage{Input: ev.Message.Usage.InputTokens}})
			}
		case "content_block_start":
			if ev.Block.Type == "tool_use" {
				calls[ev.Index] = &pending{id: ev.Block.ID, name: ev.Block.Name}
				send(ctx, ch, Event{Type: EventToolCallStart, Index: ev.Index, ID: ev.Block.ID, Name: ev.Block.Name})
			}
		case "content_block_delta":
			switch ev.Delta.Type {
			case "text_delta":
				if ev.Delta.Text != "" {
					if !send(ctx, ch, Event{Type: EventText, Text: ev.Delta.Text}) {
						return
					}
				}
			case "input_json_delta":
				if p := calls[ev.Index]; p != nil {
					p.args.WriteString(ev.Delta.PartialJSON)
					send(ctx, ch, Event{Type: EventToolCallDelta, Index: ev.Index, ArgumentsDelta: ev.Delta.PartialJSON})
				}
			}
		case "content_block_stop":
			if p := calls[ev.Index]; p != nil {
				send(ctx, ch, Event{Type: EventToolCallEnd, Index: ev.Index, ID: p.id, Name: p.name, ArgumentsDelta: p.args.String()})
				delete(calls, ev.Index)
			}
		case "message_delta":
			if ev.Usage.OutputTokens > 0 {
				send(ctx, ch, Event{Type: EventUsage, Usage: &domain.Usage{Output: ev.Usage.OutputTokens}})
			}
		case "message_stop":
			send(ctx, ch, Event{Type: EventDone})
			return
		case "error":
			send(ctx, ch, Event{Type: EventError, Err: fmt.Errorf("%s", ev.Error.Message)})
			return
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		send(ctx, ch, Event{Type: EventError, Err: fmt.Errorf("read stream: %w", err)})
		return
	}
	send(ctx, ch, Event{Type: EventDone})
}
