package llm

import (
	"encoding/json"
	"fmt"
)

// Schema dialects. A provider that only accepts a subset of JSON Schema
// declares it in Caps.SchemaDialect; tools whose schema cannot be expressed
// are removed from that model's tool set instead of being sent in a shape the
// provider will reject.
const (
	// DialectDefault passes the schema through.
	DialectDefault = ""
	// DialectOpenAI and DialectAnthropic accept the JSON Schema subset the
	// adapters already send.
	DialectOpenAI    = "openai"
	DialectAnthropic = "anthropic"
	// DialectConservative accepts only the common function-calling subset and
	// rejects everything else.
	DialectConservative = "conservative"
)

// SchemaError says why one schema cannot be expressed in a dialect.
type SchemaError struct {
	Path    string
	Keyword string
	Reason  string
}

func (e *SchemaError) Error() string {
	at := e.Path
	if at == "" {
		at = "$"
	}
	if e.Keyword != "" {
		return fmt.Sprintf("schema %s: %s is not supported (%s)", at, e.Keyword, e.Reason)
	}
	return fmt.Sprintf("schema %s: %s", at, e.Reason)
}

// ConvertSchema returns the schema in the dialect's shape. Unknown dialects
// pass through, so adding a provider does not silently drop its tools; the
// conservative dialect validates and rewrites.
func ConvertSchema(dialect string, raw json.RawMessage) (json.RawMessage, error) {
	switch dialect {
	case DialectDefault, DialectOpenAI, DialectAnthropic:
		if len(raw) == 0 {
			return raw, nil
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, &SchemaError{Reason: "not valid JSON"}
		}
		if _, ok := v.(map[string]any); !ok {
			return nil, &SchemaError{Reason: "the schema must be an object"}
		}
		return raw, nil
	case DialectConservative:
		return convertConservative(raw)
	}
	return raw, nil
}

// conservativeKeyword reports whether the dialect keeps a keyword.
func conservativeKeyword(key string) bool {
	switch key {
	case "type", "description", "properties", "required", "items", "enum",
		"additionalProperties", "minimum", "maximum", "minItems", "maxItems",
		"minLength", "maxLength":
		return true
	}
	return false
}

// conservativeAnnotation reports whether a keyword can be dropped without
// changing validation.
func conservativeAnnotation(key string) bool {
	switch key {
	case "title", "default", "examples", "$schema", "$id", "$comment",
		"deprecated", "readOnly", "writeOnly":
		return true
	}
	return false
}

func convertConservative(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, &SchemaError{Reason: "not valid JSON"}
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, &SchemaError{Reason: "the schema must be an object"}
	}
	out, err := conservativeObject(obj, "$")
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// conservativeObject walks one schema object.
func conservativeObject(in map[string]any, path string) (map[string]any, error) {
	out := map[string]any{}
	for key, value := range in {
		if conservativeAnnotation(key) {
			continue
		}
		if !conservativeKeyword(key) {
			return nil, &SchemaError{Path: path, Keyword: key, Reason: "not in the conservative dialect"}
		}
		switch key {
		case "type":
			name, ok := value.(string)
			if !ok || !conservativeType(name) {
				return nil, &SchemaError{Path: path + ".type", Reason: "must be a single supported type name"}
			}
			out[key] = name
		case "description":
			text, ok := value.(string)
			if !ok {
				return nil, &SchemaError{Path: path + ".description", Reason: "must be a string"}
			}
			out[key] = text
		case "properties":
			props, ok := value.(map[string]any)
			if !ok {
				return nil, &SchemaError{Path: path + ".properties", Reason: "must be an object"}
			}
			converted := map[string]any{}
			for name, sub := range props {
				subObj, ok := sub.(map[string]any)
				if !ok {
					return nil, &SchemaError{Path: path + ".properties." + name, Reason: "must be a schema object"}
				}
				next, err := conservativeObject(subObj, path+".properties."+name)
				if err != nil {
					return nil, err
				}
				converted[name] = next
			}
			out[key] = converted
		case "required":
			names, ok := value.([]any)
			if !ok {
				return nil, &SchemaError{Path: path + ".required", Reason: "must be an array of strings"}
			}
			for _, n := range names {
				if _, ok := n.(string); !ok {
					return nil, &SchemaError{Path: path + ".required", Reason: "must be an array of strings"}
				}
			}
			out[key] = names
		case "items":
			sub, ok := value.(map[string]any)
			if !ok {
				return nil, &SchemaError{Path: path + ".items", Reason: "must be a single schema object"}
			}
			next, err := conservativeObject(sub, path+".items")
			if err != nil {
				return nil, err
			}
			out[key] = next
		case "additionalProperties":
			if _, ok := value.(bool); !ok {
				return nil, &SchemaError{Path: path + ".additionalProperties", Reason: "must be a boolean"}
			}
			out[key] = value
		case "enum":
			list, ok := value.([]any)
			if !ok {
				return nil, &SchemaError{Path: path + ".enum", Reason: "must be an array"}
			}
			for _, item := range list {
				switch item.(type) {
				case string, float64, bool, nil:
				default:
					return nil, &SchemaError{Path: path + ".enum", Reason: "values must be scalars"}
				}
			}
			out[key] = list
		default: // numeric and length bounds
			if _, ok := value.(float64); !ok {
				return nil, &SchemaError{Path: path + "." + key, Reason: "must be a number"}
			}
			out[key] = value
		}
	}
	return out, nil
}

func conservativeType(name string) bool {
	switch name {
	case "string", "number", "integer", "boolean", "object", "array", "null":
		return true
	}
	return false
}
