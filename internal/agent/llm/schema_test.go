package llm_test

import (
	"encoding/json"
	"strings"
	"testing"

	"poietica/internal/agent/llm"
)

func TestConvertSchemaPassesThroughDefaultDialects(t *testing.T) {
	raw := json.RawMessage(`{"type":"object","anyOf":[{"required":["a"]}]}`)
	for _, dialect := range []string{"", llm.DialectOpenAI, llm.DialectAnthropic, "future-dialect"} {
		got, err := llm.ConvertSchema(dialect, raw)
		if err != nil {
			t.Fatalf("%q: %v", dialect, err)
		}
		if string(got) != string(raw) {
			t.Fatalf("%q: got %s", dialect, got)
		}
	}
}

func TestConvertSchemaConservativeDropsAnnotations(t *testing.T) {
	raw := json.RawMessage(`{
		"title":"Write","$schema":"x","type":"object",
		"properties":{
			"path":{"type":"string","description":"where","default":"a"},
			"mode":{"type":"string","enum":["a","b"]}
		},
		"required":["path"],
		"additionalProperties":false,
		"minProperties":1
	}`)
	got, err := llm.ConvertSchema(llm.DialectConservative, raw)
	if err == nil {
		t.Fatal("minProperties was accepted")
	}
	if !strings.Contains(err.Error(), "minProperties") {
		t.Fatalf("error = %v", err)
	}

	raw = json.RawMessage(`{
		"title":"Write","$schema":"x","type":"object",
		"properties":{
			"path":{"type":"string","description":"where","default":"a"},
			"mode":{"type":"string","enum":["a","b"]}
		},
		"required":["path"],
		"additionalProperties":false
	}`)
	got, err = llm.ConvertSchema(llm.DialectConservative, raw)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	for _, unwanted := range []string{"title", "$schema", "default"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("annotation %q survived: %s", unwanted, text)
		}
	}
	for _, want := range []string{`"type":"object"`, `"path"`, `"enum"`, `"additionalProperties":false`} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
}

func TestConvertSchemaConservativeRejectsUnsupported(t *testing.T) {
	cases := []string{
		`{"anyOf":[{"type":"string"}]}`,
		`{"$ref":"#/defs/x"}`,
		`{"type":["string","null"]}`,
		`{"type":"object","patternProperties":{}}`,
		`{"type":"array","items":[{"type":"string"}]}`,
		`{"type":"string","pattern":"^a"}`,
		`{"type":"object","additionalProperties":{"type":"string"}}`,
	}
	for _, raw := range cases {
		if _, err := llm.ConvertSchema(llm.DialectConservative, json.RawMessage(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
