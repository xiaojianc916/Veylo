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

type openAIClient struct {
	profile domain.Profile
}

type openAIRequest struct {
	Model         string          `json:"model"`
	Messages      []openAIMessage `json:"messages"`
	Tools         []openAITool    `json:"tools,omitempty"`
	Stream        bool            `json:"stream"`
	StreamOptions *openAIStream   `json:"stream_options,omitempty"`
	MaxTokens     int             `json:"max_tokens,omitempty"`
	Temperature   float64         `json:"temperature,omitempty"`
	// ReasoningEffort is the model's own level name, as its provider
	// reports it; WorkBuddy's proxy passes it to the upstream request.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

type openAIStream struct {
	IncludeUsage bool `json:"include_usage"`
}

type openAIMessage struct {
	Role       string           `json:"role"`
	Content    string           `json:"content,omitempty"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

type openAIToolCall struct {
	ID       string             `json:"id,omitempty"`
	Type     string             `json:"type,omitempty"`
	Function openAIFunctionCall `json:"function"`
}

type openAIFunctionCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

type openAITool struct {
	Type     string         `json:"type"`
	Function openAIToolSpec `json:"function"`
}

type openAIToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type openAIChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *openAIClient) Stream(ctx context.Context, req Request) (<-chan Event, error) {
	body := openAIRequest{
		Model:           firstNonEmpty(req.Model, c.profile.Model),
		Stream:          true,
		MaxTokens:       req.MaxTokens,
		Temperature:     req.Temperature,
		ReasoningEffort: req.ReasoningEffort,
		StreamOptions:   &openAIStream{IncludeUsage: true},
	}
	if body.MaxTokens <= 0 {
		body.MaxTokens = c.profile.MaxTokens
	}
	if req.System != "" {
		body.Messages = append(body.Messages, openAIMessage{Role: "system", Content: req.System})
	}
	for _, m := range req.Messages {
		om := openAIMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID}
		for _, tc := range m.ToolCalls {
			om.ToolCalls = append(om.ToolCalls, openAIToolCall{
				ID:   tc.ID,
				Type: "function",
				Function: openAIFunctionCall{
					Name:      tc.Name,
					Arguments: tc.Arguments,
				},
			})
		}
		body.Messages = append(body.Messages, om)
	}
	for _, t := range req.Tools {
		params := t.Parameters
		if len(params) == 0 {
			params = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		body.Tools = append(body.Tools, openAITool{
			Type: "function",
			Function: openAIToolSpec{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  params,
			},
		})
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := endpoint(c.profile.BaseURL, "/chat/completions")
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.profile.APIKey)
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
		readOpenAIStream(ctx, resp.Body, ch)
	}()
	return ch, nil
}

func readOpenAIStream(ctx context.Context, body io.Reader, ch chan<- Event) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	type pending struct {
		id, name string
		args     strings.Builder
		started  bool
	}
	calls := map[int]*pending{}
	var order []int

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk openAIChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			send(ctx, ch, Event{Type: EventError, Err: fmt.Errorf("decode stream: %w", err)})
			return
		}
		if chunk.Error != nil {
			send(ctx, ch, Event{Type: EventError, Err: fmt.Errorf("%s", chunk.Error.Message)})
			return
		}
		if chunk.Usage != nil {
			send(ctx, ch, Event{Type: EventUsage, Usage: &domain.Usage{
				Input:  chunk.Usage.PromptTokens,
				Output: chunk.Usage.CompletionTokens,
			}})
		}
		for _, choice := range chunk.Choices {
			d := choice.Delta
			if d.Content != "" {
				if !send(ctx, ch, Event{Type: EventText, Text: d.Content}) {
					return
				}
			}
			if r := firstNonEmpty(d.ReasoningContent, d.Reasoning); r != "" {
				if !send(ctx, ch, Event{Type: EventReasoning, Text: r}) {
					return
				}
			}
			for _, tc := range d.ToolCalls {
				p := calls[tc.Index]
				if p == nil {
					p = &pending{}
					calls[tc.Index] = p
					order = append(order, tc.Index)
				}
				if tc.ID != "" {
					p.id = tc.ID
				}
				if tc.Function.Name != "" {
					p.name = tc.Function.Name
				}
				if !p.started && (p.id != "" || p.name != "") {
					p.started = true
					send(ctx, ch, Event{Type: EventToolCallStart, Index: tc.Index, ID: p.id, Name: p.name})
				}
				if tc.Function.Arguments != "" {
					p.args.WriteString(tc.Function.Arguments)
					send(ctx, ch, Event{Type: EventToolCallDelta, Index: tc.Index, ArgumentsDelta: tc.Function.Arguments})
				}
			}
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		send(ctx, ch, Event{Type: EventError, Err: fmt.Errorf("read stream: %w", err)})
		return
	}
	for _, idx := range order {
		p := calls[idx]
		send(ctx, ch, Event{Type: EventToolCallEnd, Index: idx, ID: p.id, Name: p.name, ArgumentsDelta: p.args.String()})
	}
	send(ctx, ch, Event{Type: EventDone})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
