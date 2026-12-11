// Package openai adapts OpenAI-compatible chat completions endpoints: OpenAI
// itself, DeepSeek, OpenRouter, Ollama and the like.
package openai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
)

type Config struct {
	// BaseURL is the API root, without a trailing slash.
	BaseURL string
	APIKey  string
	// Models is the static catalog reported to the registry.
	Models []llm.ModelInfo
	HTTP   *http.Client
	// Headers adds provider-specific headers, such as OpenRouter's.
	Headers map[string]string
}

type Adapter struct {
	cfg Config
}

func New(cfg Config) *Adapter {
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 10 * time.Minute}
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &Adapter{cfg: cfg}
}

func (a *Adapter) Family() llm.Family { return core.FamilyOpenAIChat }

func (a *Adapter) Models(context.Context) ([]llm.ModelInfo, error) { return a.cfg.Models, nil }

func (a *Adapter) Stream(ctx context.Context, req llm.Request) (llm.Stream, error) {
	body := map[string]any{
		"model":       req.Model,
		"messages":    encodeMessages(req),
		"stream":      true,
		"temperature": req.Temperature,
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	// The chat-completions spelling of a reasoning level. A proxy that picks
	// its own default only does so while the field is absent.
	if req.Reasoning != "" {
		body["reasoning_effort"] = req.Reasoning
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  json.RawMessage(t.Parameters),
				},
			})
		}
		body["tools"] = tools
	}
	body["stream_options"] = map[string]any{"include_usage": true}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("openai: encode request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.BaseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if a.cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+a.cfg.APIKey)
	}
	for k, v := range a.cfg.Headers {
		httpReq.Header.Set(k, v)
	}
	resp, err := a.cfg.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("openai: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
		return nil, errorFromBody(resp.StatusCode, resp.Header.Get("Retry-After"), data)
	}
	return &stream{body: resp.Body, sse: llm.NewSSEReader(resp.Body)}, nil
}

// errorFromBody turns a chat-completions error body into an APIError, preferring
// the nested error.message; otherwise the stored failure reason would be the
// whole JSON document, which the conversation then shows to the user.
func errorFromBody(status int, retryAfter string, body []byte) *llm.APIError {
	message := strings.TrimSpace(string(body))
	code := ""
	var shaped struct {
		Error struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &shaped) == nil && shaped.Error.Message != "" {
		message = shaped.Error.Message
		code = shaped.Error.Code
	}
	return &llm.APIError{
		Status: status, Code: code, Message: message,
		Retryable:  status == 429 || status >= 500,
		RetryDelay: llm.ParseRetryAfter(retryAfter, time.Now()),
	}
}

func encodeMessages(req llm.Request) []map[string]any {
	var out []map[string]any
	if req.System != "" {
		out = append(out, map[string]any{"role": "system", "content": req.System})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case core.RoleUser:
			out = append(out, map[string]any{"role": "user", "content": chatContent(m, req)})
		case core.RoleSystem:
			out = append(out, map[string]any{"role": "system", "content": llm.TextOf(m)})
		case core.RoleAssistant:
			msg := map[string]any{"role": "assistant", "content": llm.TextOf(m)}
			var calls []map[string]any
			for _, p := range m.Parts {
				if p.Kind != core.PartToolCall || p.Call == nil {
					continue
				}
				calls = append(calls, map[string]any{
					"id":   llm.ProviderID(p.Call.ID),
					"type": "function",
					"function": map[string]any{
						"name":      p.Call.Name,
						"arguments": string(p.Call.Args),
					},
				})
			}
			if len(calls) > 0 {
				msg["tool_calls"] = calls
			}
			out = append(out, msg)
			// chat-completions requires tool results after the assistant
			// message that requested them.
			var images []map[string]any
			for _, p := range m.Parts {
				if p.Kind == core.PartToolResult && p.Result != nil {
					out = append(out, map[string]any{
						"role":         "tool",
						"tool_call_id": llm.ProviderID(p.Result.CallID),
						"content":      resultText(p.Result),
					})
					images = append(images, resultImages(p.Result, req)...)
				}
			}
			if len(images) > 0 {
				// chat-completions tool messages are text-only; expose the
				// media in the user turn that follows the tool results.
				content := append([]map[string]any{{"type": "text", "text": "Attached image(s) from the tool result:"}}, images...)
				out = append(out, map[string]any{"role": "user", "content": content})
			}
		}
	}
	return out
}

// chatContent renders a user message, switching to the multimodal array form
// only when it actually contains an image.
func chatContent(m core.Message, req llm.Request) any {
	var blocks []map[string]any
	hasImage := false
	for _, part := range m.Parts {
		switch part.Kind {
		case core.PartImage:
			if block := chatImage(part, req); block != nil {
				blocks = append(blocks, block)
				hasImage = true
			}
		case core.PartFile:
			name := part.Name
			if name == "" {
				name = "attachment"
			}
			blocks = append(blocks, map[string]any{
				"type": "text",
				"text": "[attached file: " + name + " (" + part.MIME + ")]",
			})
		default:
			if part.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
			}
		}
	}
	if !hasImage {
		return llm.TextOf(m)
	}
	return blocks
}

func resultImages(r *core.ToolResult, req llm.Request) []map[string]any {
	var out []map[string]any
	for _, part := range r.Content {
		if part.Kind != core.PartImage {
			continue
		}
		if block := chatImage(part, req); block != nil {
			out = append(out, block)
		}
	}
	return out
}

func chatImage(part core.Part, req llm.Request) map[string]any {
	if req.Media == nil || part.BlobHash == "" {
		return nil
	}
	data, err := req.Media(part.BlobHash)
	if err != nil || len(data) == 0 {
		return nil
	}
	mime := part.MIME
	if mime == "" {
		mime = "image/png"
	}
	return map[string]any{
		"type": "image_url",
		"image_url": map[string]any{
			"url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
		},
	}
}

func resultText(r *core.ToolResult) string {
	var b strings.Builder
	for _, p := range r.Content {
		if p.Kind == core.PartText {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

type stream struct {
	body    io.ReadCloser
	sse     *llm.SSEReader
	done    bool
	pending []llm.Chunk
}

type wireChunk struct {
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
		// Cached is a subset of PromptTokens on providers that report it.
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		// Reasoning is a subset of CompletionTokens on reasoning models.
		CompletionTokensDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func (s *stream) Recv() (llm.Chunk, error) {
	for {
		if len(s.pending) > 0 {
			next := s.pending[0]
			s.pending = s.pending[1:]
			return next, nil
		}
		if s.done {
			return llm.Chunk{}, io.EOF
		}
		event, data, err := s.sse.Next()
		if err != nil {
			return llm.Chunk{}, err
		}
		if len(data) == 0 {
			continue
		}
		if string(data) == "[DONE]" {
			s.done = true
			return llm.Chunk{Kind: llm.StreamDone}, nil
		}
		var chunk wireChunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			continue // a keep-alive or a provider's non-JSON notice
		}
		if chunk.Error != nil {
			return llm.Chunk{}, &llm.APIError{Message: chunk.Error.Message, Code: chunk.Error.Type}
		}
		if chunk.Usage != nil {
			usage := &core.TokenUsage{
				InputTokens:     chunk.Usage.PromptTokens,
				OutputTokens:    chunk.Usage.CompletionTokens,
				CacheReadTokens: chunk.Usage.PromptTokensDetails.CachedTokens,
				ReasoningTokens: chunk.Usage.CompletionTokensDetails.ReasoningTokens,
			}
			return llm.Chunk{Kind: llm.StreamUsage, Usage: usage}, nil
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		if reason := chunk.Choices[0].FinishReason; reason != "" {
			s.pending = append(s.pending, llm.Chunk{Kind: llm.StreamDone, Reason: reason})
		}
		delta := chunk.Choices[0].Delta
		if delta.ReasoningContent != "" || delta.Reasoning != "" {
			text := delta.ReasoningContent
			if text == "" {
				text = delta.Reasoning
			}
			return llm.Chunk{Kind: llm.StreamReasoning, Text: text}, nil
		}
		if len(delta.ToolCalls) > 0 {
			for _, tc := range delta.ToolCalls {
				s.pending = append(s.pending, llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{
					Index: tc.Index, ID: tc.ID, Name: tc.Function.Name, Args: tc.Function.Arguments,
				}})
			}
			next := s.pending[0]
			s.pending = s.pending[1:]
			return next, nil
		}
		if delta.Content != "" {
			return llm.Chunk{Kind: llm.StreamText, Text: delta.Content}, nil
		}
		if len(s.pending) > 0 {
			next := s.pending[0]
			s.pending = s.pending[1:]
			return next, nil
		}
		_ = event
	}
}

func (s *stream) Close() error { return s.body.Close() }
