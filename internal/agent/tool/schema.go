package tool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"veylo/internal/kit/errs"
)

// ValidateSchema checks args against a JSON Schema subset: type, properties,
// required, additionalProperties, items, enum, const, numeric and length
// bounds, and anyOf/oneOf/allOf. It covers what tools declare; unknown
// keywords are ignored rather than rejected, so a richer schema still runs.
//
// A validation failure is returned as a model-visible error: the model is
// expected to correct its arguments, not the user.
func ValidateSchema(schema, args json.RawMessage) error {
	if len(schema) == 0 {
		return nil
	}
	var s map[string]any
	if err := json.Unmarshal(schema, &s); err != nil {
		return errs.Newf(errs.ErrInvalid, "tool schema is not an object")
	}
	var v any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &v); err != nil {
			return errs.Newf(errs.ErrInvalid, "arguments are not valid JSON: %v", err)
		}
	}
	return validateValue(s, v, "$")
}

func validateValue(schema map[string]any, v any, path string) error {
	if typ, ok := schema["type"]; ok {
		if err := checkType(typ, v, path); err != nil {
			return err
		}
	}
	if enum, ok := schema["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if equalJSON(e, v) {
				found = true
				break
			}
		}
		if !found {
			return errs.Newf(errs.ErrInvalid, "%s: %v is not one of the allowed values", path, v)
		}
	}
	if c, ok := schema["const"]; ok && !equalJSON(c, v) {
		return errs.Newf(errs.ErrInvalid, "%s: must equal %v", path, c)
	}
	if err := checkBounds(schema, v, path); err != nil {
		return err
	}
	switch val := v.(type) {
	case map[string]any:
		if err := checkObject(schema, val, path); err != nil {
			return err
		}
	case []any:
		if itemSchema, ok := schema["items"].(map[string]any); ok {
			for i, item := range val {
				if err := validateValue(itemSchema, item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	}
	for _, key := range []string{"allOf"} {
		if list, ok := schema[key].([]any); ok {
			for _, sub := range list {
				if m, ok := sub.(map[string]any); ok {
					if err := validateValue(m, v, path); err != nil {
						return err
					}
				}
			}
		}
	}
	if list, ok := schema["anyOf"].([]any); ok {
		matched := 0
		for _, sub := range list {
			if m, ok := sub.(map[string]any); ok && validateValue(m, v, path) == nil {
				matched++
			}
		}
		if matched == 0 {
			return errs.Newf(errs.ErrInvalid, "%s: matches none of the alternatives", path)
		}
	}
	if list, ok := schema["oneOf"].([]any); ok {
		matched := 0
		for _, sub := range list {
			if m, ok := sub.(map[string]any); ok && validateValue(m, v, path) == nil {
				matched++
			}
		}
		if matched != 1 {
			return errs.Newf(errs.ErrInvalid, "%s: must match exactly one alternative", path)
		}
	}
	return nil
}

func checkType(typ any, v any, path string) error {
	switch t := typ.(type) {
	case string:
		if !typeMatches(t, v) {
			return errs.Newf(errs.ErrInvalid, "%s: want %s, have %s", path, t, jsonType(v))
		}
	case []any:
		for _, one := range t {
			if name, ok := one.(string); ok && typeMatches(name, v) {
				return nil
			}
		}
		return errs.Newf(errs.ErrInvalid, "%s: none of the declared types match %s", path, jsonType(v))
	}
	return nil
}

func typeMatches(name string, v any) bool {
	switch name {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "number":
		_, ok := v.(float64)
		return ok
	case "integer":
		n, ok := v.(float64)
		return ok && n == float64(int64(n))
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "null":
		return v == nil
	}
	return true
}

func jsonType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	}
	return "unknown"
}

func checkObject(schema map[string]any, obj map[string]any, path string) error {
	if required, ok := schema["required"].([]any); ok {
		for _, r := range required {
			name, _ := r.(string)
			if _, present := obj[name]; !present {
				return errs.Newf(errs.ErrInvalid, "%s: missing required property %q", path, name)
			}
		}
	}
	props, _ := schema["properties"].(map[string]any)
	for key, value := range obj {
		if sub, ok := props[key].(map[string]any); ok {
			if err := validateValue(sub, value, path+"."+key); err != nil {
				return err
			}
			continue
		}
		if additional, ok := schema["additionalProperties"]; ok {
			switch a := additional.(type) {
			case bool:
				if !a {
					return errs.Newf(errs.ErrInvalid, "%s: unknown property %q", path, key)
				}
			case map[string]any:
				if err := validateValue(a, value, path+"."+key); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func checkBounds(schema map[string]any, v any, path string) error {
	num, isNum := v.(float64)
	if isNum {
		if min, ok := schema["minimum"].(float64); ok && num < min {
			return errs.Newf(errs.ErrInvalid, "%s: %v is below the minimum %v", path, num, min)
		}
		if max, ok := schema["maximum"].(float64); ok && num > max {
			return errs.Newf(errs.ErrInvalid, "%s: %v is above the maximum %v", path, num, max)
		}
	}
	if str, ok := v.(string); ok {
		if min, ok := schema["minLength"].(float64); ok && float64(len([]rune(str))) < min {
			return errs.Newf(errs.ErrInvalid, "%s: shorter than %v characters", path, min)
		}
		if max, ok := schema["maxLength"].(float64); ok && float64(len([]rune(str))) > max {
			return errs.Newf(errs.ErrInvalid, "%s: longer than %v characters", path, max)
		}
	}
	if list, ok := v.([]any); ok {
		if min, ok := schema["minItems"].(float64); ok && float64(len(list)) < min {
			return errs.Newf(errs.ErrInvalid, "%s: fewer than %v items", path, min)
		}
		if max, ok := schema["maxItems"].(float64); ok && float64(len(list)) > max {
			return errs.Newf(errs.ErrInvalid, "%s: more than %v items", path, max)
		}
	}
	return nil
}

func equalJSON(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ab, bb)
}

// NormalizeArgs coerces values the model habitually writes with the wrong JSON
// type into the type the tool's schema declares: "50" → 50 for an integer,
// "true"/"1" → true for a boolean. ZCode normalizes per tool; doing it from the
// schema keeps every tool consistent and must run before ValidateSchema.
func NormalizeArgs(schema, args json.RawMessage) (json.RawMessage, bool) {
	if len(schema) == 0 || len(args) == 0 {
		return args, false
	}
	var s map[string]any
	if json.Unmarshal(schema, &s) != nil {
		return args, false
	}
	var v any
	if json.Unmarshal(args, &v) != nil {
		return args, false
	}
	changed := normalizeValue(s, v)
	if !changed {
		return args, false
	}
	out, err := json.Marshal(v)
	if err != nil {
		return args, false
	}
	return out, true
}

func normalizeValue(schema map[string]any, v any) bool {
	changed := false
	switch value := v.(type) {
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		for key, raw := range value {
			sub, ok := props[key].(map[string]any)
			if !ok {
				continue
			}
			if next, ok := coerceScalar(sub, raw); ok {
				value[key] = next
				changed = true
				continue
			}
			if normalizeValue(sub, raw) {
				changed = true
			}
		}
	case []any:
		items, _ := schema["items"].(map[string]any)
		if items != nil {
			for i, item := range value {
				if next, ok := coerceScalar(items, item); ok {
					value[i] = next
					changed = true
					continue
				}
				if normalizeValue(items, item) {
					changed = true
				}
			}
		}
	}
	return changed
}

// coerceScalar applies the scalar coercions for one property.
func coerceScalar(schema map[string]any, raw any) (any, bool) {
	tname, _ := schema["type"].(string)
	switch tname {
	case "integer", "number":
		switch value := raw.(type) {
		case string:
			text := strings.TrimSpace(value)
			if n, err := strconv.ParseFloat(text, 64); err == nil {
				if tname == "integer" && n != float64(int64(n)) {
					return raw, false
				}
				return n, true
			}
		case []any:
			if len(value) == 1 {
				if next, ok := coerceScalar(schema, value[0]); ok {
					return next, true
				}
				return value[0], true
			}
		}
	case "boolean":
		switch value := raw.(type) {
		case string:
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "true", "1", "yes", "y", "on":
				return true, true
			case "false", "0", "no", "n", "off":
				return false, true
			}
		case float64:
			if value == 1 {
				return true, true
			}
			if value == 0 {
				return false, true
			}
		}
	}
	return raw, false
}
