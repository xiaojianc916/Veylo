package tool_test

import (
	"encoding/json"
	"testing"

	"veylo/internal/agent/tool"
)

func TestNormalizeArgsCoercesScalars(t *testing.T) {
	schema := json.RawMessage(`{
		"type":"object",
		"properties":{
			"limit":{"type":"integer"},
			"offset":{"type":"integer"},
			"replace_all":{"type":"boolean"},
			"path":{"type":"string"}
		}
	}`)
	raw := json.RawMessage(`{"limit":"50","offset":[3],"replace_all":"yes","path":"a"}`)
	out, changed := tool.NormalizeArgs(schema, raw)
	if !changed {
		t.Fatal("no change reported")
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["limit"] != float64(50) || got["offset"] != float64(3) || got["replace_all"] != true || got["path"] != "a" {
		t.Fatalf("normalized = %#v", got)
	}
	if err := tool.ValidateSchema(schema, out); err != nil {
		t.Fatalf("normalized args fail validation: %v", err)
	}
	// A non-numeric string is left for validation to reject.
	bad := json.RawMessage(`{"limit":"many"}`)
	if _, changed := tool.NormalizeArgs(schema, bad); changed {
		t.Fatal("invalid numeric string was coerced")
	}
}
