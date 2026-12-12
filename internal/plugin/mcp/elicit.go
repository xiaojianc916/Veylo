package mcp

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"veylo/internal/agent/core"
)

func elicitationFields(schema json.RawMessage) []core.ElicitationField {
	if len(schema) == 0 {
		return nil
	}
	var doc struct {
		Properties map[string]struct {
			Type        string          `json:"type"`
			Title       string          `json:"title"`
			Description string          `json:"description"`
			Enum        []string        `json:"enum"`
			Default     json.RawMessage `json:"default"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(schema, &doc); err != nil {
		return nil
	}
	required := map[string]bool{}
	for _, name := range doc.Required {
		required[name] = true
	}
	names := make([]string, 0, len(doc.Properties))
	for name := range doc.Properties {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]core.ElicitationField, 0, len(names))
	for _, name := range names {
		prop := doc.Properties[name]
		field := core.ElicitationField{
			Name: name, Title: prop.Title, Hint: prop.Description,
			Required: required[name], Options: prop.Enum,
		}
		switch {
		case len(prop.Enum) > 0:
			field.Kind = "enum"
		case prop.Type != "":
			field.Kind = prop.Type
		default:
			field.Kind = "string"
		}
		if len(prop.Default) > 0 {
			var text string
			if json.Unmarshal(prop.Default, &text) == nil {
				field.Default = text
			} else {
				field.Default = strings.Trim(string(prop.Default), `"`)
			}
		}
		out = append(out, field)
	}
	return out
}

func askElicitation(ctx context.Context, interact core.Interactor, server string, params json.RawMessage) (json.RawMessage, error) {
	if interact == nil {
		return json.RawMessage(`{"action":"decline"}`), nil
	}
	var req struct {
		Message         string          `json:"message"`
		RequestedSchema json.RawMessage `json:"requestedSchema"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, err
	}
	fields := elicitationFields(req.RequestedSchema)
	payload, err := json.Marshal(core.ElicitationRequest{
		Server: server, Message: req.Message, Fields: fields,
	})
	if err != nil {
		return nil, err
	}
	resp, err := interact.Request(ctx, core.Interaction{
		Kind: core.InteractionElicitation, Payload: payload,
	})
	if err != nil || !resp.Answered {
		return json.RawMessage(`{"action":"decline"}`), nil
	}
	var answer core.ElicitationResponse
	if err := json.Unmarshal(resp.Data, &answer); err != nil || answer.Action == "" {
		return json.RawMessage(`{"action":"decline"}`), nil
	}
	out := map[string]any{"action": answer.Action}
	if len(answer.Content) > 0 && answer.Action == "accept" {
		content := map[string]any{}
		for name, value := range answer.Content {
			content[name] = coerceValue(fields, name, value)
		}
		out["content"] = content
	}
	return json.Marshal(out)
}

func coerceValue(fields []core.ElicitationField, name, value string) any {
	for _, field := range fields {
		if field.Name != name {
			continue
		}
		switch field.Kind {
		case "number":
			if f, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				return f
			}
		case "integer":
			if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
				return n
			}
		case "boolean":
			return strings.EqualFold(strings.TrimSpace(value), "true")
		}
		return value
	}
	return value
}
