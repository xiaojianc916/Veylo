package workbuddy

import (
	"encoding/json"
	"os"
	"testing"
)

// TestCatalogLoads keeps the extension's own catalog valid and complete: every
// message in the source language exists in the shipping language.
func TestCatalogLoads(t *testing.T) {
	catalog, err := newCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	if got := catalog.Format("zh-Hans", "wbAccounts", nil); got != "账号" {
		t.Fatalf("zh-Hans wbAccounts = %q", got)
	}
	if got := catalog.Format("en", "wbAccounts", nil); got != "Accounts" {
		t.Fatalf("en wbAccounts = %q", got)
	}
	if got := catalog.Format("en", "wbRemoveTitle", map[string]any{"name": "A"}); got != "Remove A?" {
		t.Fatalf("placeholder = %q", got)
	}

	en := readMessages(t, "locales/en.json")
	zh := readMessages(t, "locales/zh-Hans.json")
	for key := range en {
		if key[0] == '@' {
			continue
		}
		if _, ok := zh[key]; !ok {
			t.Errorf("zh-Hans is missing %s", key)
		}
	}
}

// readMessages parses one catalog file.
func readMessages(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
