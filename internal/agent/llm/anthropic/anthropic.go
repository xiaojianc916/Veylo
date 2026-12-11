// Package anthropic adapts the Messages API, including extended thinking.
// Thinking blocks carry a signature that must be sent back exactly; the
// adapter stores each block's raw JSON in core.Opaque and re-emits it only to
// the same family and model.
package anthropic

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
	BaseURL string
	APIKey  string
	Models  []llm.ModelInfo
	HTTP    *http.Client
	// Version is the anthropic-version header. Empty uses 2023-06-01.
	Version string
}

type Adapter struct{ cfg Config }

func New(cfg Config) *Adapter {
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 10 * time.Minute}
	}
	if cfg.Version == "" {
		cfg.Version = "2023-06-01"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &Adapter{cfg: cfg}
}

func (a *Adapter) Family() llm.Family { return core.FamilyAnthropic }

func (a *Adapter) Models(context.Context) ([]llm.ModelInfo, error) { return a.cfg.Models, nil }

func (a *Adapter) Stream(ctx context.Context, req llm.Request) (llm.Stream, error) {
	system, messages := encodeMessages(req)
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	body := map[string]any{
		"model":      req.Model,
		"max_tokens": maxTokens,
		"messages":   messages,
		"stream":     true,
	}
	if system != "" {
		body["system"] = system
	}
	if req.Reasoning != "" {
		budget := maxTokens / 2
		if budget < 1024 {
			budget = 1024
		}
		if budget > 8192 {
			budget = 8192
		}
		body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
		if maxTokens <= budget {
			body["max_tokens"] = budget + 1024
		}
	} else if req.Temperature > 0 {
		body["temperature"] = req.Temperature
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			var schema any
			if len(t.Parameters) > 0 {
				_ = json.Unmarshal(t.Parameters, &schema)
			}
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"name": t.Name, "description": t.Description, "input_schema": schema,
			})
		}
		if req.Cache && len(tools) > 0 {
			// Caching the whole tool block is what makes a long tool set
			// cheap on every subsequent request.
			tools[len(tools)-1]["cache_control"] = map[string]any{"type": "ephemeral"}
		}
		body["tools"] = tools
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("anthropic: encode request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.BaseURL+"/v1/messages", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("anthropic-version", a.cfg.Version)
	if a.cfg.APIKey != "" {
		httpReq.Header.Set("x-api-key", a.cfg.APIKey)
	}
	resp, err := a.cfg.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("anthropic: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
		return nil, &llm.APIError{
			Status: resp.StatusCode, Message: strings.TrimSpace(string(data)),
			Retryable:  resp.StatusCode == 429 || resp.StatusCode == 529 || resp.StatusCode >= 500,
			RetryDelay: llm.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
		}
	}
	return &stream{body: resp.Body, sse: llm.NewSSEReader(resp.Body), model: req.Model}, nil
}

// encodeMessages renders the conversation in Messages API shape, merging
// consecutive messages of the same role, which the API requires.
func encodeMessages(req llm.Request) (string, []map[string]any) {
	var systemParts []string
	if req.System != "" {
		systemParts = append(systemParts, req.System)
	}
	var out []map[string]any
	appendBlocks := func(role string, blocks []map[string]any) {
		if len(blocks) == 0 {
			return
		}
		if len(out) > 0 && out[len(out)-1]["role"] == role {
			if existing, ok := out[len(out)-1]["content"].([]map[string]any); ok {
				out[len(out)-1]["content"] = append(existing, blocks...)
				return
			}
		}
		out = append(out, map[string]any{"role": role, "content": blocks})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case core.RoleUser:
			var blocks []map[string]any
			for _, part := range m.Parts {
				switch part.Kind {
				case core.PartImage:
					if block := imageBlock(part, req); block != nil {
						blocks = append(blocks, block)
					}
				case core.PartFile:
					if block := documentBlock(part, req); block != nil {
						blocks = append(blocks, block)
					}
				default:
					if part.Text != "" {
						blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
					}
				}
			}
			if len(blocks) == 0 {
				blocks = []map[string]any{{"type": "text", "text": llm.TextOf(m)}}
			}
			appendBlocks("user", blocks)
		case core.RoleSystem:
			systemParts = append(systemParts, llm.TextOf(m))
		case core.RoleAssistant:
			var blocks []map[string]any
			var results []map[string]any
			// Thinking blocks go first and unchanged: Anthropic requires the
			// original block before the text it produced.
			for _, p := range m.Parts {
				if p.Opaque != nil && llm.CompatibleOpaque(p.Opaque, core.FamilyAnthropic, req.Model) {
					blocks = append(blocks, rawBlock(p.Opaque))
				}
			}
			for _, p := range m.Parts {
				switch p.Kind {
				case core.PartReasoning:
					// Thinking is only sent back as its original opaque block.
				case core.PartText:
					if p.Text != "" {
						blocks = append(blocks, map[string]any{"type": "text", "text": p.Text})
					}
				case core.PartToolCall:
					if p.Call == nil {
						continue
					}
					args, _ := llm.DecodeArgs(p.Call.Args)
					blocks = append(blocks, map[string]any{
						"type": "tool_use", "id": llm.ProviderID(p.Call.ID),
						"name": p.Call.Name, "input": args,
					})
				case core.PartToolResult:
					if p.Result != nil {
						results = append(results, map[string]any{
							"type": "tool_result", "tool_use_id": llm.ProviderID(p.Result.CallID),
							"content": toolResultContent(p.Result, req), "is_error": p.Result.IsError,
						})
					}
				case core.PartImage, core.PartFile:
					blocks = append(blocks, map[string]any{"type": "text", "text": "[attached: " + p.Name + "]"})
				}
			}
			appendBlocks("assistant", blocks)
			appendBlocks("user", results)
		}
	}
	return strings.Join(systemParts, "\n\n"), out
}

// toolResultContent renders a tool result as a string or as content blocks
// when it carries an image.
func toolResultContent(r *core.ToolResult, req llm.Request) any {
	var blocks []map[string]any
	hasImage := false
	for _, part := range r.Content {
		if part.Kind == core.PartImage {
			if block := imageBlock(part, req); block != nil {
				blocks = append(blocks, block)
				hasImage = true
			}
			continue
		}
		if part.Kind == core.PartFile {
			if block := documentBlock(part, req); block != nil {
				blocks = append(blocks, block)
				hasImage = true
			}
			continue
		}
		if part.Kind == core.PartText && part.Text != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
		}
	}
	if !hasImage {
		return resultText(r)
	}
	return blocks
}

// imageBlock builds an Anthropic base64 image block from the blob store.
func imageBlock(part core.Part, req llm.Request) map[string]any {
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
		"type": "image",
		"source": map[string]any{
			"type": "base64", "media_type": mime,
			"data": base64.StdEncoding.EncodeToString(data),
		},
	}
}

// documentBlock builds a base64 PDF document block.
func documentBlock(part core.Part, req llm.Request) map[string]any {
	if req.Media == nil || part.BlobHash == "" {
		return nil
	}
	data, err := req.Media(part.BlobHash)
	if err != nil || len(data) == 0 {
		return nil
	}
	mime := part.MIME
	if mime == "" {
		mime = "application/pdf"
	}
	return map[string]any{
		"type": "document",
		"source": map[string]any{
			"type": "base64", "media_type": mime,
			"data": base64.StdEncoding.EncodeToString(data),
		},
	}
}

func rawBlock(o *core.Opaque) map[string]any {
	var block map[string]any
	if err := json.Unmarshal(o.Data, &block); err == nil && block != nil {
		return block
	}
	return map[string]any{"type": "text", "text": string(o.Data)}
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
	body  io.ReadCloser
	sse   *llm.SSEReader
	model string
	done  bool

	pending  []llm.Chunk
	thinking map[int]*thinkingBlock
	calls    map[int]*llm.CallDelta
}

type thinkingBlock struct {
	text      strings.Builder
	signature string
}

type wireEvent struct {
	Type    string `json:"type"`
	Message *struct {
		Usage struct {
			InputTokens              int `json:"input_tokens"`
			OutputTokens             int `json:"output_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
	Index        int             `json:"index"`
	ContentBlock json.RawMessage `json:"content_block"`
	Delta        json.RawMessage `json:"delta"`
	Usage        *struct {
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

type blockStart struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Thinking  string          `json:"thinking"`
	Signature string          `json:"signature"`
	Data      json.RawMessage `json:"data"`
}

type blockDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	Thinking    string `json:"thinking"`
	Signature   string `json:"signature"`
	PartialJSON string `json:"partial_json"`
}

func (s *stream) Recv() (llm.Chunk, error) {
	if s.thinking == nil {
		s.thinking = map[int]*thinkingBlock{}
		s.calls = map[int]*llm.CallDelta{}
	}
	for {
		if len(s.pending) > 0 {
			next := s.pending[0]
			s.pending = s.pending[1:]
			return next, nil
		}
		if s.done {
			return llm.Chunk{}, io.EOF
		}
		_, data, err := s.sse.Next()
		if err != nil {
			return llm.Chunk{}, err
		}
		if len(data) == 0 {
			continue
		}
		var ev wireEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			continue
		}
		switch ev.Type {
		case "message_start":
			if ev.Message != nil {
				u := ev.Message.Usage
				// The wire reports the uncached prompt separately; TokenUsage
				// carries the full prompt with cache reads as a subset, which is
				// what anchored context estimates and usage totals need.
				return llm.Chunk{Kind: llm.StreamUsage, Usage: &core.TokenUsage{
					InputTokens:     u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens,
					OutputTokens:    u.OutputTokens,
					CacheReadTokens: u.CacheReadInputTokens, CacheWriteTokens: u.CacheCreationInputTokens,
				}}, nil
			}
		case "content_block_start":
			var start blockStart
			if err := json.Unmarshal(ev.ContentBlock, &start); err != nil {
				continue
			}
			switch start.Type {
			case "thinking":
				tb := &thinkingBlock{}
				tb.text.WriteString(start.Thinking)
				tb.signature = start.Signature
				s.thinking[ev.Index] = tb
			case "redacted_thinking":
				raw := append(json.RawMessage(nil), ev.ContentBlock...)
				return llm.Chunk{Kind: llm.StreamReasoning, Opaque: &core.Opaque{
					Family: core.FamilyAnthropic, Model: s.model, Kind: "redacted_thinking", Data: raw,
				}}, nil
			case "tool_use":
				call := &llm.CallDelta{Index: ev.Index, ID: start.ID, Name: start.Name}
				s.calls[ev.Index] = call
				return llm.Chunk{Kind: llm.StreamCall, Call: call}, nil
			}
		case "content_block_delta":
			var delta blockDelta
			if err := json.Unmarshal(ev.Delta, &delta); err != nil {
				continue
			}
			switch delta.Type {
			case "text_delta":
				return llm.Chunk{Kind: llm.StreamText, Text: delta.Text}, nil
			case "thinking_delta":
				if tb := s.thinking[ev.Index]; tb != nil {
					tb.text.WriteString(delta.Thinking)
				}
				return llm.Chunk{Kind: llm.StreamReasoning, Text: delta.Thinking}, nil
			case "signature_delta":
				if tb := s.thinking[ev.Index]; tb != nil {
					tb.signature = delta.Signature
				}
			case "input_json_delta":
				call := s.calls[ev.Index]
				if call == nil {
					call = &llm.CallDelta{Index: ev.Index}
					s.calls[ev.Index] = call
				}
				call.Args += delta.PartialJSON
				return llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{
					Index: ev.Index, Args: delta.PartialJSON,
				}}, nil
			}
		case "content_block_stop":
			if tb := s.thinking[ev.Index]; tb != nil {
				raw, _ := json.Marshal(map[string]any{
					"type": "thinking", "thinking": tb.text.String(), "signature": tb.signature,
				})
				delete(s.thinking, ev.Index)
				return llm.Chunk{Kind: llm.StreamReasoning, Opaque: &core.Opaque{
					Family: core.FamilyAnthropic, Model: s.model, Kind: "thinking", Data: raw,
				}}, nil
			}
		case "message_delta":
			var delta struct {
				StopReason string `json:"stop_reason"`
			}
			_ = json.Unmarshal(ev.Delta, &delta)
			if delta.StopReason != "" {
				s.pending = append(s.pending, llm.Chunk{Kind: llm.StreamDone, Reason: delta.StopReason})
			}
			if ev.Usage != nil && ev.Usage.OutputTokens > 0 {
				return llm.Chunk{Kind: llm.StreamUsage, Usage: &core.TokenUsage{OutputTokens: ev.Usage.OutputTokens}}, nil
			}
			if len(s.pending) > 0 {
				next := s.pending[0]
				s.pending = s.pending[1:]
				return next, nil
			}
		case "message_stop":
			s.done = true
			return llm.Chunk{Kind: llm.StreamDone}, nil
		case "error":
			if ev.Error != nil {
				return llm.Chunk{}, &llm.APIError{Message: ev.Error.Message, Code: ev.Error.Type}
			}
		}
	}
}

func (s *stream) Close() error { return s.body.Close() }
