package locales

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"testing"
)

// TestCatalogsAreComplete is the coverage gate plan §3.11 asks for: mygo's own
// check reports missing translations as warnings, so CI needs a hard failure
// when the shipping language lacks a message or its placeholders.
func TestCatalogsAreComplete(t *testing.T) {
	en := readCatalog(t, "en.json")
	zh := readCatalog(t, "zh-Hans.json")
	if len(en) == 0 || len(zh) == 0 {
		t.Fatal("a catalog is empty")
	}
	var missing, extra, mismatched []string
	for key, source := range en {
		if key[0] == '@' {
			continue
		}
		translated, ok := zh[key]
		if !ok {
			missing = append(missing, key)
			continue
		}
		if got, want := placeholders(translated), placeholders(source); got != want {
			mismatched = append(mismatched, key+": "+got+" vs "+want)
		}
	}
	for key := range zh {
		if key[0] == '@' {
			continue
		}
		if _, ok := en[key]; !ok {
			extra = append(extra, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	sort.Strings(mismatched)
	for _, key := range missing {
		t.Errorf("zh-Hans is missing %s", key)
	}
	for _, key := range extra {
		t.Errorf("zh-Hans has %s, which en does not", key)
	}
	for _, item := range mismatched {
		t.Errorf("placeholders differ: %s", item)
	}
}

// readCatalog parses one catalog file.
func readCatalog(t *testing.T, name string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		var message string
		if err := json.Unmarshal(value, &message); err == nil {
			out[key] = message
		}
	}
	return out
}

// placeholders returns the sorted placeholder names of one message.
var placeholderPattern = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)

func placeholders(message string) string {
	matches := placeholderPattern.FindAllStringSubmatch(message, -1)
	names := make([]string, 0, len(matches))
	for _, match := range matches {
		names = append(names, match[1])
	}
	sort.Strings(names)
	out := ""
	for _, name := range names {
		out += name + ","
	}
	return out
}
