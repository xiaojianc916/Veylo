package hook_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"poietica/internal/agent/core"
	"poietica/internal/agent/hook"
)

func fixed(id string, src hook.Source, events ...hook.Event) *hook.Func {
	return &hook.Func{
		HookID: id, HookSource: src, HookEvents: events,
		Fn: func(context.Context, hook.Input) (hook.Output, error) { return hook.Output{}, nil },
	}
}

func TestOrderingAndTrust(t *testing.T) {
	set := hook.NewSet(hook.Options{TrustedWorkspace: false})
	_ = set.Add(fixed("p.hook", hook.SourcePlugin, hook.PreToolUse))
	_ = set.Add(fixed("w.hook", hook.SourceWorkspace, hook.PreToolUse))
	_ = set.Add(fixed("u.b", hook.SourceUser, hook.PreToolUse))
	_ = set.Add(fixed("u.a", hook.SourceUser, hook.PreToolUse))

	got := set.For(hook.PreToolUse)
	want := []string{"u.a", "u.b", "p.hook"}
	if len(got) != len(want) {
		t.Fatalf("hooks = %d", len(got))
	}
	for i, id := range want {
		if got[i].ID() != id {
			t.Fatalf("order = %v", ids(got))
		}
	}

	set = hook.NewSet(hook.Options{TrustedWorkspace: true})
	_ = set.Add(fixed("w.hook", hook.SourceWorkspace, hook.PreToolUse))
	if len(set.For(hook.PreToolUse)) != 1 {
		t.Fatal("trusted workspace hook did not run")
	}
}

func TestDenyShortCircuits(t *testing.T) {
	var secondRan bool
	set := hook.NewSet(hook.Options{})
	_ = set.Add(&hook.Func{
		HookID: "u.deny", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.PreToolUse},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Decision: hook.DecisionDeny, Reason: "nope"}, nil
		},
	})
	_ = set.Add(&hook.Func{
		HookID: "u.next", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.PreToolUse},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			secondRan = true
			return hook.Output{}, nil
		},
	})
	res := set.Run(context.Background(), hook.PreToolUse, hook.Input{})
	if res.Decision != hook.DecisionDeny || res.Reason != "nope" {
		t.Fatalf("result = %+v", res)
	}
	if secondRan {
		t.Fatal("hook after deny ran")
	}
}

func TestAllowOnlyFromUser(t *testing.T) {
	set := hook.NewSet(hook.Options{})
	_ = set.Add(&hook.Func{
		HookID: "p.allow", HookSource: hook.SourcePlugin, HookEvents: []hook.Event{hook.PreToolUse},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Decision: hook.DecisionAllow}, nil
		},
	})
	res := set.Run(context.Background(), hook.PreToolUse, hook.Input{})
	if res.AllowByUser || res.Decision == hook.DecisionAllow {
		t.Fatalf("plugin allow leaked: %+v", res)
	}

	set = hook.NewSet(hook.Options{})
	_ = set.Add(&hook.Func{
		HookID: "u.allow", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.PreToolUse},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Decision: hook.DecisionAllow}, nil
		},
	})
	res = set.Run(context.Background(), hook.PreToolUse, hook.Input{})
	if !res.AllowByUser {
		t.Fatalf("user allow not reported: %+v", res)
	}
}

func TestPreToolUseFailureAsks(t *testing.T) {
	failing := &hook.Func{
		HookID: "u.fail", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.PreToolUse},
		Fn: func(context.Context, hook.Input) (hook.Output, error) { return hook.Output{}, errors.New("crashed") },
	}
	set := hook.NewSet(hook.Options{})
	_ = set.Add(failing)
	res := set.Run(context.Background(), hook.PreToolUse, hook.Input{})
	if res.Decision != hook.DecisionAsk || !strings.Contains(res.Reason, "failed") {
		t.Fatalf("failure = %+v", res)
	}
	if len(res.Diagnostics) != 1 {
		t.Fatalf("diagnostics = %+v", res.Diagnostics)
	}

	headless := hook.NewSet(hook.Options{Headless: true})
	_ = headless.Add(failing)
	if res := headless.Run(context.Background(), hook.PreToolUse, hook.Input{}); res.Decision != hook.DecisionDeny {
		t.Fatalf("headless failure = %+v", res)
	}
}

func TestFailureBlockDenies(t *testing.T) {
	set := hook.NewSet(hook.Options{})
	_ = set.Add(&hook.Func{
		HookID: "u.block", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.PreToolUse}, Block: true,
		Fn: func(context.Context, hook.Input) (hook.Output, error) { return hook.Output{}, errors.New("down") },
	})
	if res := set.Run(context.Background(), hook.PreToolUse, hook.Input{}); res.Decision != hook.DecisionDeny {
		t.Fatalf("blocking failure = %+v", res)
	}
}

func TestNonUserBlockRejected(t *testing.T) {
	set := hook.NewSet(hook.Options{})
	err := set.Add(&hook.Func{HookID: "p.block", HookSource: hook.SourcePlugin, Block: true, HookEvents: []hook.Event{hook.PreToolUse}})
	if err == nil {
		t.Fatal("plugin failure:block accepted")
	}
}

func TestFiveFailuresDisable(t *testing.T) {
	set := hook.NewSet(hook.Options{})
	_ = set.Add(&hook.Func{
		HookID: "u.flaky", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.PostToolUse},
		Fn: func(context.Context, hook.Input) (hook.Output, error) { return hook.Output{}, errors.New("no") },
	})
	for i := 0; i < 5; i++ {
		set.Run(context.Background(), hook.PostToolUse, hook.Input{})
	}
	if !set.Disabled("u.flaky") {
		t.Fatal("hook not disabled after five failures")
	}
	if len(set.For(hook.PostToolUse)) != 0 {
		t.Fatal("disabled hook still runs")
	}
}

func TestContextIsCapped(t *testing.T) {
	set := hook.NewSet(hook.Options{MaxContext: 64})
	_ = set.Add(&hook.Func{
		HookID: "u.ctx", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.SessionStart},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Context: strings.Repeat("x", 100)}, nil
		},
	})
	res := set.Run(context.Background(), hook.SessionStart, hook.Input{})
	if len(res.Context) != 64 {
		t.Fatalf("context length = %d", len(res.Context))
	}
}

func TestArgRewrite(t *testing.T) {
	set := hook.NewSet(hook.Options{})
	_ = set.Add(&hook.Func{
		HookID: "u.fmt", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.PreToolUse},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Args: []byte(`{"path":"formatted.go"}`)}, nil
		},
	})
	res := set.Run(context.Background(), hook.PreToolUse, hook.Input{Args: []byte(`{"path":"x.go"}`)})
	if string(res.Args) != `{"path":"formatted.go"}` {
		t.Fatalf("args = %s", res.Args)
	}
}

func TestStopContinuationLimit(t *testing.T) {
	set := hook.NewSet(hook.Options{})
	_ = set.Add(&hook.Func{
		HookID: "u.more", HookSource: hook.SourceUser, HookEvents: []hook.Event{hook.Stop},
		Fn: func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Continue: true}, nil
		},
	})
	turn := core.NewTurnID()
	for i := 0; i < 3; i++ {
		if res := set.StopRun(context.Background(), hook.Input{Turn: turn}); !res.Continue {
			t.Fatalf("continuation %d refused", i)
		}
	}
	if res := set.StopRun(context.Background(), hook.Input{Turn: turn}); res.Continue {
		t.Fatal("fourth continuation allowed")
	}
}

func TestDuplicateIDRejected(t *testing.T) {
	set := hook.NewSet(hook.Options{})
	_ = set.Add(fixed("a", hook.SourceUser, hook.PreToolUse))
	if err := set.Add(fixed("a", hook.SourceUser, hook.PreToolUse)); err == nil {
		t.Fatal("duplicate hook ID accepted")
	}
}

func ids(hooks []hook.Hook) []string {
	out := make([]string, len(hooks))
	for i, h := range hooks {
		out[i] = h.ID()
	}
	return out
}
