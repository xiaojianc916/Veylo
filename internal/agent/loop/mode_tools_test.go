package loop

import (
	"errors"
	"net"
	"testing"

	"veylo/internal/agent/llm"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/tool"
)

// TestPlanModeHidesWriteTools checks plan 5.8: plan mode does not offer tools
// that can only write, while read tools and shell (whose plan may be read-only)
// stay visible.
func TestPlanModeHidesWriteTools(t *testing.T) {
	reg := tool.NewRegistry()
	add := func(id string, effects tool.Effects) {
		if err := reg.Add(&tool.Func{S: tool.Spec{
			ID: tool.ID(id), Title: id, MaxEffects: effects,
		}}); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	add("builtin/fs/read", tool.EffectRead)
	add("builtin/fs/edit", tool.EffectWrite)
	add("builtin/memory", tool.EffectRead|tool.EffectWrite)
	add("builtin/tools/shell", tool.EffectExec|tool.EffectWrite)
	set := tool.Resolve(reg, nil, nil)

	plan := modeTools(set, policy.ModePlan)
	if _, ok := plan.Lookup("edit"); ok {
		t.Fatal("plan mode offered the edit tool")
	}
	if _, ok := plan.Lookup("memory"); ok {
		t.Fatal("plan mode offered a write-only memory tool")
	}
	if _, ok := plan.Lookup("read"); !ok {
		t.Fatal("plan mode hid the read tool")
	}
	if _, ok := plan.Lookup("shell"); !ok {
		t.Fatal("plan mode hid shell, whose read-only commands are allowed")
	}
	if got := modeTools(set, policy.ModeAsk); got != set {
		t.Fatal("ask mode changed the tool set")
	}
}

// TestErrorCode checks plan 5.6's failed-turn classification.
func TestErrorCode(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&llm.APIError{Status: 401}, "auth"},
		{&llm.APIError{Status: 403}, "auth"},
		{&llm.APIError{Status: 400}, "invalid_request"},
		{&llm.APIError{Status: 429}, "rate_limited"},
		{&llm.APIError{Status: 503}, "server_error"},
		{&llm.APIError{Status: 418}, "api_error"},
		{&net.DNSError{Err: "no such host"}, "network"},
		{errors.New("broken"), "error"},
	}
	for _, tc := range cases {
		if got := errorCode(tc.err); got != tc.want {
			t.Fatalf("%v = %q, want %q", tc.err, got, tc.want)
		}
	}
}
