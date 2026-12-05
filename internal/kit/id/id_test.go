package id_test

import (
	"strings"
	"testing"

	"poietica/internal/kit/id"
)

func TestNewRoundTrips(t *testing.T) {
	a := id.New()
	if len(a.String()) != 26 {
		t.Fatalf("ID length = %d, want 26: %q", len(a.String()), a)
	}
	parsed, err := id.Parse(a.String())
	if err != nil {
		t.Fatalf("Parse(%q): %v", a, err)
	}
	if parsed != a {
		t.Fatalf("Parse(%q) = %q", a, parsed)
	}
	if a.IsZero() {
		t.Fatal("new ID is zero")
	}
}

func TestNewIsUnique(t *testing.T) {
	seen := map[id.ID]bool{}
	for range 1000 {
		v := id.New()
		if seen[v] {
			t.Fatalf("duplicate ID %q", v)
		}
		seen[v] = true
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	cases := []string{"", "short", strings.Repeat("a", 27), strings.ToUpper(id.New().String()), strings.Repeat("1", 26)}
	for _, s := range cases {
		if _, err := id.Parse(s); err == nil {
			t.Errorf("Parse(%q) succeeded, want error", s)
		}
	}
}
