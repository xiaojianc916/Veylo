package permission

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"poietica/internal/domain"
	"poietica/internal/tools"
)

func capFor(t tools.Tool, args string) Capability {
	return CapabilityFromTool(t, json.RawMessage(args))
}

func TestServicePostureMatrix(t *testing.T) {
	write := tools.Tool{Name: "write_file", ReadOnly: false, SideEffect: "workspace", Permission: "edit", Risk: "medium"}
	read := tools.Tool{Name: "read_file", ReadOnly: true, SideEffect: "none", Permission: "read", Risk: "low"}
	shell := tools.Tool{Name: "run_command", ReadOnly: false, SideEffect: "system", Permission: "shell", Risk: "high",
		DestructiveFunc: func(args json.RawMessage) bool { return strings.Contains(string(args), "rm -rf") }}
	svc := New(Config{})
	cases := []struct {
		mode domain.ApprovalMode
		cap  Capability
		args string
		want Decision
	}{
		{domain.ApprovalPlan, capFor(read, "{}"), "{}", Allow},
		{domain.ApprovalPlan, capFor(write, "{}"), "{}", Deny},
		{domain.ApprovalBuild, capFor(read, "{}"), "{}", Allow},
		{domain.ApprovalBuild, capFor(write, "{}"), "{}", Ask},
		{domain.ApprovalEdit, capFor(write, "{}"), "{}", Allow},
		{domain.ApprovalEdit, capFor(shell, `{"command":"ls"}`), `{"command":"ls"}`, Ask},
		{domain.ApprovalYolo, capFor(write, "{}"), "{}", Allow},
		{domain.ApprovalGuarded, capFor(shell, `{"command":"ls"}`), `{"command":"ls"}`, Allow},
		{domain.ApprovalGuarded, capFor(shell, `{"command":"rm -rf build"}`), `{"command":"rm -rf build"}`, Ask},
	}
	for i, tc := range cases {
		got := svc.Decide(tc.mode, tc.cap, tc.args)
		if got.Decision != tc.want {
			t.Errorf("case %d: %s (%s), want %s", i, got.Decision, got.Reason, tc.want)
		}
	}
}

func TestServiceRulesOverrideMode(t *testing.T) {
	write := tools.Tool{Name: "write_file", ReadOnly: false, SideEffect: "workspace", Permission: "edit", Risk: "medium"}
	svc := New(Config{Rules: []Rule{
		{ID: "allow-write", Scope: "project", Tool: "write_file", Decision: Allow, Reason: "trusted"},
	}})
	got := svc.Decide(domain.ApprovalBuild, capFor(write, "{}"), "{}")
	if got.Decision != Allow || got.RuleID != "allow-write" {
		t.Fatalf("got = %+v", got)
	}
	svc = New(Config{DisallowedTools: map[string]bool{"write_file": true}})
	if got := svc.Decide(domain.ApprovalYolo, capFor(write, "{}"), "{}"); got.Decision != Deny {
		t.Fatalf("disallowed tool = %+v", got)
	}
}

func TestBrokerResolveAndCancel(t *testing.T) {
	b := NewBroker()
	done := make(chan Resolution, 1)
	go func() {
		res, err := b.Request(context.Background(), Request{ID: "r1", ToolName: "write_file"})
		if err != nil {
			t.Errorf("request: %v", err)
		}
		done <- res
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(b.Pending()) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := b.Resolve("r1", Resolution{Decision: Allow, Remember: true, Scope: "project"}); err != nil {
		t.Fatal(err)
	}
	res := <-done
	if res.Decision != Allow || !res.Remember {
		t.Fatalf("res = %+v", res)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := b.Request(ctx, Request{ID: "r2"}); err == nil {
		t.Fatal("expected cancellation")
	}
	if len(b.Pending()) != 0 {
		t.Fatalf("pending leaked: %+v", b.Pending())
	}
}

func TestDenyAllFailsClosed(t *testing.T) {
	res, err := DenyAll{}.Request(context.Background(), Request{})
	if err != nil || res.Decision != Deny {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}
