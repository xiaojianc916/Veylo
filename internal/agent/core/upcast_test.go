package core_test

import (
	"encoding/json"
	"testing"

	"veylo/internal/agent/core"
)

// TestUpcastMechanism covers the event-payload version gate: current payloads
// pass through, a zero version is read as v1, and a payload from a newer build
// is refused rather than guessed at (plan 5.4).
func TestUpcastMechanism(t *testing.T) {
	raw := json.RawMessage(`{"status":"completed"}`)
	if v := core.LatestVersion(core.TypeTurnEnded); v != 1 {
		t.Fatalf("latest version = %d", v)
	}
	if !core.Known(core.TypeTurnEnded) {
		t.Fatal("a known type is not Known")
	}
	if core.Known("future.event") {
		t.Fatal("an unknown type is Known")
	}
	out, ok := core.Upcast(core.TypeTurnEnded, 1, raw)
	if !ok || string(out) != string(raw) {
		t.Fatalf("v1 upcast = %s, %v", out, ok)
	}
	out, ok = core.Upcast(core.TypeTurnEnded, 0, raw)
	if !ok || string(out) != string(raw) {
		t.Fatalf("v0 upcast = %s, %v", out, ok)
	}
	if _, ok := core.Upcast(core.TypeTurnEnded, 2, raw); ok {
		t.Fatal("a newer payload was accepted")
	}
	if _, ok := core.Upcast("future.event", 1, raw); ok {
		t.Fatal("an unknown event type was accepted")
	}
}
