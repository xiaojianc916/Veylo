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

// ResponsesAdapter speaks the OpenAI Responses API (POST /responses). It is a
// separate family from chat completions because the wire format, the tool
// shape and the reasoning items differ; a conversation may switch between them
// only across a turn boundary.
type ResponsesAdapter struct {
	cfg Config
}

func NewResponses(cfg Config) *ResponsesAdapter {
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 10 * time.Minute}
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &ResponsesAdapter{cfg: cfg}
}

func (a *ResponsesAdapter) Family() llm.Family { return core.FamilyOpenAIResponses }

func (a *ResponsesAdapter) Models(context.Context) ([]llm.ModelInfo, error) { return a.cfg.Models, nil }

func (a *ResponsesAdapter) Stream(ctx context.Context, req llm.Request) (llm.Stream, error) {
	body := map[string]any{
		"model":  req.Model,
		"input":  encodeResponsesInput(req),
		"stream": true,
	}
	if req.System != "" {
		body["instructions"] = req.System
	}
	if req.MaxTokens > 0 {
		body["max_output_tokens"] = req.MaxTokens
	}
	if req.Temperature > 0 {
		body["temperature"] = req.Temperature
	}
	if req.Reasoning != "" {
		body["reasoning"] = map[string]any{"effort": req.Reasoning}
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{
				"type": "function", "name": t.Name, "description": t.Description,
				"parameters": json.RawMessage(t.Parameters),
			})
		}
		body["tools"] = tools
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("openai responses: encode request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.BaseURL+"/responses", bytes.NewReader(raw))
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
		return nil, fmt.Errorf("openai responses: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
		return nil, errorFromBody(resp.StatusCode, resp.Header.Get("Retry-After"), data)
	}
	return &responsesStream{
		body: resp.Body, sse: llm.NewSSEReader(resp.Body),
		family: core.FamilyOpenAIResponses, model: req.Model,
	}, nil
}

// encodeResponsesInput flattens the normalized history into Responses items.
// Assistant text is an output_text message, each call is a function_call item,
// each result is a function_call_output, and a compatible reasoning item is
// replayed byte for byte.
func encodeResponsesInput(req llm.Request) []map[string]any {
	var out []map[string]any
	for _, m := range req.Messages {
		switch m.Role {
		case core.RoleUser, core.RoleSystem:
			out = append(out, map[string]any{
				"role": string(m.Role), "content": responsesContent(m, req),
			})
		case core.RoleAssistant:
			for _, p := range m.Parts {
				if p.Kind == core.PartReasoning && llm.CompatibleOpaque(p.Opaque, core.FamilyOpenAIResponses, req.Model) {
					var item map[string]any
					if json.Unmarshal(p.Opaque.Data, &item) == nil && item != nil {
						out = append(out, item)
					}
				}
			}
			if text := llm.TextOf(m); text != "" {
				out = append(out, map[string]any{
					"role":    "assistant",
					"content": []map[string]any{{"type": "output_text", "text": text}},
				})
			}
			for _, p := range m.Parts {
				if p.Kind == core.PartToolCall && p.Call != nil {
					args := string(p.Call.Args)
					if args == "" {
						args = "{}"
					}
					out = append(out, map[string]any{
						"type": "function_call", "call_id": llm.ProviderID(p.Call.ID),
						"name": p.Call.Name, "arguments": args,
					})
				}
			}
			var images []map[string]any
			for _, p := range m.Parts {
				if p.Kind == core.PartToolResult && p.Result != nil {
					out = append(out, map[string]any{
						"type": "function_call_output", "call_id": llm.ProviderID(p.Result.CallID),
						"output": resultText(p.Result),
					})
					images = append(images, responsesImages(p.Result, req)...)
				}
			}
			if len(images) > 0 {
				content := append([]map[string]any{{"type": "input_text", "text": "Attached image(s) from the tool result:"}}, images...)
				out = append(out, map[string]any{"role": "user", "content": content})
			}
		}
	}
	if out == nil {
		return []map[string]any{}
	}
	return out
}

// responsesContent renders a user/system message as input_text blocks plus
// input_image blocks when media is present.
func responsesContent(m core.Message, req llm.Request) []map[string]any {
	var blocks []map[string]any
	for _, part := range m.Parts {
		switch part.Kind {
		case core.PartImage:
			if block := responsesImage(part, req); block != nil {
				blocks = append(blocks, block)
			}
		case core.PartFile:
			if block := responsesFile(part, req); block != nil {
				blocks = append(blocks, block)
			}
		default:
			if part.Text != "" {
				blocks = append(blocks, map[string]any{"type": "input_text", "text": part.Text})
			}
		}
	}
	if len(blocks) == 0 {
		blocks = append(blocks, map[string]any{"type": "input_text", "text": llm.TextOf(m)})
	}
	return blocks
}

func responsesImages(r *core.ToolResult, req llm.Request) []map[string]any {
	var out []map[string]any
	for _, part := range r.Content {
		if part.Kind == core.PartFile {
			if block := responsesFile(part, req); block != nil {
				out = append(out, block)
			}
			continue
		}
		if part.Kind != core.PartImage {
			continue
		}
		if block := responsesImage(part, req); block != nil {
			out = append(out, block)
		}
	}
	return out
}

func responsesImage(part core.Part, req llm.Request) map[string]any {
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
		"type":      "input_image",
		"image_url": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
	}
}

func responsesFile(part core.Part, req llm.Request) map[string]any {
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
	name := part.Name
	if name == "" {
		name = "document.pdf"
	}
	return map[string]any{
		"type": "input_file", "filename": name,
		"file_data": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
	}
}

type responsesStream struct {
	body        io.ReadCloser
	sse         *llm.SSEReader
	family      core.Family
	model       string
	pending     []llm.Chunk
	currentCall int
	done        bool
}

func (s *responsesStream) Close() error { return s.body.Close() }

func (s *responsesStream) Recv() (llm.Chunk, error) {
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
		if len(data) == 0 || string(data) == "[DONE]" {
			if string(data) == "[DONE]" {
				s.done = true
				return llm.Chunk{Kind: llm.StreamDone}, nil
			}
			continue
		}
		var event struct {
			Type        string          `json:"type"`
			Delta       string          `json:"delta"`
			OutputIndex int             `json:"output_index"`
			Item        json.RawMessage `json:"item"`
			Response    struct {
				StopReason string `json:"stop_reason"`
				Usage      struct {
					InputTokens        int `json:"input_tokens"`
					OutputTokens       int `json:"output_tokens"`
					InputTokensDetails struct {
						CachedTokens int `json:"cached_tokens"`
					} `json:"input_tokens_details"`
					OutputTokensDetails struct {
						ReasoningTokens int `json:"reasoning_tokens"`
					} `json:"output_tokens_details"`
				} `json:"usage"`
				Error *struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			} `json:"response"`
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(data, &event); err != nil {
			continue // a keep-alive or a non-JSON notice
		}
		switch event.Type {
		case "response.output_text.delta":
			if event.Delta != "" {
				return llm.Chunk{Kind: llm.StreamText, Text: event.Delta}, nil
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			if event.Delta != "" {
				return llm.Chunk{Kind: llm.StreamReasoning, Text: event.Delta}, nil
			}
		case "response.output_item.added":
			var item struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				CallID    string `json:"call_id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			}
			if json.Unmarshal(event.Item, &item) == nil && item.Type == "function_call" {
				id := item.CallID
				if id == "" {
					id = item.ID
				}
				s.currentCall = event.OutputIndex
				return llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{
					Index: event.OutputIndex, ID: id, Name: item.Name, Args: item.Arguments,
				}}, nil
			}
		case "response.function_call_arguments.delta":
			if event.Delta != "" {
				return llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{
					Index: s.currentCall, Args: event.Delta,
				}}, nil
			}
		case "response.output_item.done":
			var item struct {
				Type             string `json:"type"`
				EncryptedContent string `json:"encrypted_content"`
			}
			if json.Unmarshal(event.Item, &item) == nil && item.Type == "reasoning" {
				raw := event.Item
				return llm.Chunk{Kind: llm.StreamReasoning, Opaque: &core.Opaque{
					Family: s.family, Model: s.model, Kind: "reasoning_item", Data: raw,
				}}, nil
			}
		case "response.completed":
			usage := core.TokenUsage{
				InputTokens:     event.Response.Usage.InputTokens,
				OutputTokens:    event.Response.Usage.OutputTokens,
				CacheReadTokens: event.Response.Usage.InputTokensDetails.CachedTokens,
				ReasoningTokens: event.Response.Usage.OutputTokensDetails.ReasoningTokens,
			}
			s.done = true
			s.pending = append(s.pending, llm.Chunk{Kind: llm.StreamDone, Reason: event.Response.StopReason})
			return llm.Chunk{Kind: llm.StreamUsage, Usage: &usage}, nil
		case "response.failed", "error":
			apiErr := event.Error
			if apiErr == nil {
				apiErr = event.Response.Error
			}
			message := "the response failed"
			code := ""
			if apiErr != nil {
				if apiErr.Message != "" {
					message = apiErr.Message
				}
				code = apiErr.Code
			}
			return llm.Chunk{}, &llm.APIError{
				Message: message, Code: code,
				Retryable: retryableCode(code),
			}
		}
	}
}

func retryableCode(code string) bool {
	code = strings.ToLower(code)
	for _, needle := range []string{"rate_limit", "overloaded", "server_error", "timeout", "unavailable"} {
		if strings.Contains(code, needle) {
			return true
		}
	}
	return false
}
