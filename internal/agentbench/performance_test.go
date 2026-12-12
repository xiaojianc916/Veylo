package agentbench

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/session"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tool"
	"veylo/internal/agent/tools"
)

// ------------------------------------------------------------------- turns

func benchTurn(b *testing.B, opts agentOptions) {
	b.Helper()
	if opts.provider == nil {
		opts.provider = newProvider(opts.scripts...)
	}
	opts.provider.noCapture = true
	h := newAgentHarness(b, opts)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		h.freshSession()
		b.StartTimer()
		h.submit("bench turn", "auto")
	}
}

func BenchmarkTurnEmpty(b *testing.B) {
	benchTurn(b, agentOptions{scripts: [][]llm.Chunk{say("ok")}})
}

func BenchmarkTurnOneTool(b *testing.B) {
	h := newAgentHarness(b, agentOptions{
		scripts: [][]llm.Chunk{
			toolStep(callChunk("read", `{"file_path":"input.txt"}`)),
			say("done"),
		},
	})
	h.provider.noCapture = true
	writeWorkspaceFile(b, h.root, "input.txt", strings.Repeat("line\n", 400))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		h.freshSession()
		b.StartTimer()
		h.submit("read and answer", "auto")
	}
}

func BenchmarkTurnFourSteps(b *testing.B) {
	h := newAgentHarness(b, agentOptions{
		scripts: [][]llm.Chunk{
			toolStep(callChunk("read", `{"file_path":"a.txt"}`)),
			toolStep(callChunk("glob", `{"pattern":"**/*.txt"}`)),
			toolStep(callChunk("grep", `{"pattern":"needle","output_mode":"content"}`)),
			toolStep(callChunk("read", `{"file_path":"b.txt"}`)),
			say("done"),
		},
	})
	h.provider.noCapture = true
	writeWorkspaceFile(b, h.root, "a.txt", strings.Repeat("needle line\n", 50))
	writeWorkspaceFile(b, h.root, "b.txt", strings.Repeat("other line\n", 50))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		h.freshSession()
		b.StartTimer()
		h.submit("four steps", "auto")
	}
}

func BenchmarkTurnParallelTools8(b *testing.B) {
	chunks := make([]llm.Chunk, 0, 9)
	for i := 0; i < 8; i++ {
		chunks = append(chunks, llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{
			Index: i, Name: "read", Args: fmt.Sprintf(`{"file_path":"f%d.txt"}`, i),
		}})
	}
	chunks = append(chunks, doneChunk("tool_use"))
	h := newAgentHarness(b, agentOptions{
		scripts: [][]llm.Chunk{chunks, say("done")},
	})
	h.provider.noCapture = true
	for i := 0; i < 8; i++ {
		writeWorkspaceFile(b, h.root, fmt.Sprintf("f%d.txt", i), strings.Repeat("row\n", 100))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		h.freshSession()
		b.StartTimer()
		h.submit("parallel reads", "auto")
	}
}

// ------------------------------------------------------------- file tools

func BenchmarkRead1MB(b *testing.B) {
	f := newFixture(b, fixtureOptions{})
	content := strings.Repeat("abcdefghij\n", 100_000)
	writeWorkspaceFile(b, f.root, "big.txt", content)
	b.SetBytes(int64(len(content)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.state = tool.NewReadState()
		f.call("builtin/fs/read", map[string]any{"file_path": "big.txt", "limit": 200_000})
	}
}

func BenchmarkRead2000Lines(b *testing.B) {
	f := newFixture(b, fixtureOptions{})
	var sb strings.Builder
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&sb, "line %04d: the quick brown fox jumps over the lazy dog\n", i)
	}
	writeWorkspaceFile(b, f.root, "lines.txt", sb.String())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.state = tool.NewReadState()
		f.call("builtin/fs/read", map[string]any{"file_path": "lines.txt"})
	}
}

func BenchmarkGrep200Files(b *testing.B) {
	f := newFixture(b, fixtureOptions{})
	for i := 0; i < 200; i++ {
		var sb strings.Builder
		for line := 0; line < 60; line++ {
			if line == 30 {
				fmt.Fprintf(&sb, "needle in file %d\n", i)
			} else {
				fmt.Fprintf(&sb, "filler line %d of file %d\n", line, i)
			}
		}
		writeWorkspaceFile(b, f.root, fmt.Sprintf("dir%02d/file%03d.go", i%10, i), sb.String())
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.call("builtin/fs/grep", map[string]any{"pattern": "needle", "output_mode": "files_with_matches"})
	}
}

func BenchmarkGlob1000Files(b *testing.B) {
	f := newFixture(b, fixtureOptions{})
	for i := 0; i < 1000; i++ {
		writeWorkspaceFile(b, f.root, fmt.Sprintf("pkg%02d/file%04d.go", i%20, i), "package x\n")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.call("builtin/fs/glob", map[string]any{"pattern": "**/*.go"})
	}
}

func BenchmarkEditExact(b *testing.B) {
	f := newFixture(b, fixtureOptions{})
	var sb strings.Builder
	for i := 0; i < 200; i++ {
		if i == 100 {
			fmt.Fprintf(&sb, "target = %d\n", i)
		} else {
			fmt.Fprintf(&sb, "value_%d = %d\n", i, i)
		}
	}
	content := sb.String()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		writeWorkspaceFile(b, f.root, "edit.go", content)
		f.state = tool.NewReadState()
		f.call("builtin/fs/read", map[string]any{"file_path": "edit.go"})
		b.StartTimer()
		f.call("builtin/fs/edit", map[string]any{
			"file_path": "edit.go", "old_string": "target = 100", "new_string": "target = 200",
		})
	}
}

func BenchmarkEditFuzzy(b *testing.B) {
	f := newFixture(b, fixtureOptions{})
	content := "func f() {\n    target = 100\n}\n"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		writeWorkspaceFile(b, f.root, "fuzzy.go", content)
		f.state = tool.NewReadState()
		f.call("builtin/fs/read", map[string]any{"file_path": "fuzzy.go"})
		b.StartTimer()
		f.call("builtin/fs/edit", map[string]any{
			"file_path": "fuzzy.go", "old_string": "  target = 100", "new_string": "  target = 200",
		})
	}
}

func BenchmarkApplyPatch(b *testing.B) {
	f := newFixture(b, fixtureOptions{})
	patch := "*** Begin Patch\n*** Update File: patch.txt\n@@\n-old value\n+new value\n*** End Patch"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		writeWorkspaceFile(b, f.root, "patch.txt", "old value\n")
		b.StartTimer()
		f.call("builtin/fs/apply_patch", map[string]any{"patch_text": patch})
	}
}

func BenchmarkWriteAtomic(b *testing.B) {
	f := newFixture(b, fixtureOptions{})
	content := strings.Repeat("w", 32_000)
	writeWorkspaceFile(b, f.root, "write.txt", "old\n")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		writeWorkspaceFile(b, f.root, "write.txt", "old\n")
		f.state = tool.NewReadState()
		f.call("builtin/fs/read", map[string]any{"file_path": "write.txt"})
		b.StartTimer()
		f.call("builtin/fs/write", map[string]any{"file_path": "write.txt", "content": content})
	}
}

// ------------------------------------------------------- prompt/compaction

func benchToolDefs(b *testing.B) []prompt.ToolDef {
	b.Helper()
	registry := tool.NewRegistry()
	if err := tools.Register(registry); err != nil {
		b.Fatal(err)
	}
	set := tool.Resolve(registry, nil, nil)
	out := make([]prompt.ToolDef, 0, len(set.Entries))
	for _, entry := range set.Entries {
		out = append(out, prompt.ToolDef{
			Name: entry.Model, Description: entry.Spec.Description,
			Parameters: entry.Spec.Schema,
		})
	}
	return out
}

func benchMessages(n int) []core.Message {
	out := make([]core.Message, 0, n)
	for i := 0; i < n; i++ {
		role := core.RoleUser
		if i%2 == 1 {
			role = core.RoleAssistant
		}
		out = append(out, core.Message{Role: role, Parts: []core.Part{{
			Kind: core.PartText, Text: fmt.Sprintf("message %d: %s", i, strings.Repeat("context ", 12)),
		}}})
	}
	return out
}

func BenchmarkPromptAssemble20(b *testing.B) {
	toolDefs := benchToolDefs(b)
	messages := benchMessages(20)
	input := prompt.Input{
		System: "benchmark system", Tools: toolDefs,
		Static: []string{"# gitStatus\nclean"}, History: messages,
		Dynamic: []string{"# Current date\nToday's date is 2026-12-10."},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := prompt.Assemble(input)
		if p.System == "" {
			b.Fatal("assembled an empty system prompt")
		}
	}
}

func BenchmarkPromptAssemble1000(b *testing.B) {
	toolDefs := benchToolDefs(b)
	input := prompt.Input{
		System: "benchmark system", Tools: toolDefs,
		Static: []string{"# gitStatus\nclean"}, History: benchMessages(1000),
		Dynamic: []string{"# Current date\nToday's date is 2026-12-10."},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := prompt.Assemble(input)
		if len(p.Messages) != 1001 {
			b.Fatalf("assembled %d messages", len(p.Messages))
		}
	}
}

func BenchmarkEstimate1000Messages(b *testing.B) {
	messages := benchMessages(1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if n := prompt.Estimate(messages); n <= 0 {
			b.Fatal("empty estimate")
		}
	}
}

func BenchmarkPrune500(b *testing.B) {
	messages := make([]core.Message, 0, 500)
	for i := 0; i < 500; i++ {
		call := core.NewCallID()
		messages = append(messages, core.Message{Role: core.RoleAssistant, Parts: []core.Part{
			{Kind: core.PartToolCall, Call: &core.ToolCall{ID: call, Name: "read"}},
			{Kind: core.PartToolResult, Result: &core.ToolResult{
				CallID: call, Content: []core.Part{{Kind: core.PartText, Text: strings.Repeat("x", 2000)}},
			}},
		}})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pruned := prompt.Prune(messages, prompt.PruneOptions{})
		if pruned.Blanked == 0 || len(pruned.Messages) != len(messages) {
			b.Fatalf("blanked=%d len=%d", pruned.Blanked, len(pruned.Messages))
		}
	}
}

func BenchmarkRepair1000(b *testing.B) {
	messages := make([]core.Message, 0, 1000)
	for i := 0; i < 1000; i++ {
		call := core.NewCallID()
		parts := []core.Part{{Kind: core.PartToolCall, Call: &core.ToolCall{ID: call, Name: "read"}}}
		if i%2 == 0 {
			parts = append(parts, core.Part{Kind: core.PartToolResult, Result: &core.ToolResult{
				CallID: call, Content: []core.Part{{Kind: core.PartText, Text: "result"}},
			}})
		}
		messages = append(messages, core.Message{Role: core.RoleAssistant, Parts: parts})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if out := prompt.Repair(messages); len(out) != len(messages) {
			b.Fatalf("repaired %d messages", len(out))
		}
	}
}

// ----------------------------------------------------------------- sessions

// benchEvents builds a log body with n events ending in a finished turn.
func benchEvents(n int) []core.SessionEvent {
	turn := core.NewTurnID()
	events := make([]core.SessionEvent, 0, n+2)
	events = append(events,
		core.SessionEvent{Type: core.TypeTurnStarted, Turn: turn, Payload: rawJSON(core.TurnStartedData{Model: "bench-model", Mode: "auto"})},
	)
	for len(events) < n {
		call := core.NewCallID()
		events = append(events,
			core.SessionEvent{Type: core.TypeMessageAssistant, Turn: turn, Payload: rawJSON(core.MessageData{Message: core.Message{
				Role: core.RoleAssistant, Parts: []core.Part{
					{Kind: core.PartText, Text: strings.Repeat("text ", 20)},
					{Kind: core.PartToolCall, Call: &core.ToolCall{ID: call, Name: "read", Args: json.RawMessage(`{"file_path":"x"}`)}},
				},
			}})},
			core.SessionEvent{Type: core.TypeToolFinished, Turn: turn, Payload: rawJSON(core.ToolFinishedData{
				Call: call, Name: "read", Status: "ok", Executed: core.ExecutedNo,
				Result: &core.MessageData{Message: core.Message{Role: core.RoleTool,
					Parts: []core.Part{{Kind: core.PartText, Text: strings.Repeat("y", 400)}}}},
			})},
		)
	}
	events = append(events, core.SessionEvent{Type: core.TypeTurnEnded, Turn: turn, Payload: rawJSON(core.TurnEndedData{Status: "completed"})})
	return events
}

func benchSeededLog(b *testing.B, n int) (*store.Memory, core.SessionID, []core.SessionEvent) {
	b.Helper()
	mem := store.NewMemory()
	id := core.NewSessionID()
	events := benchEvents(n)
	if err := mem.Append(context.Background(), id, events); err != nil {
		b.Fatal(err)
	}
	return mem, id, events
}

func BenchmarkProjectionReplay1000(b *testing.B) {
	mem, id, _ := benchSeededLog(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		actor, err := session.NewActor(context.Background(), session.ActorDeps{Log: mem, Model: "bench-model"}, id)
		if err != nil {
			b.Fatal(err)
		}
		actor.Close()
	}
}

func BenchmarkSessionOpen1000(b *testing.B) {
	// 1000 turns, each a user + assistant message pair.
	mem := store.NewMemory()
	id := core.NewSessionID()
	var events []core.SessionEvent
	user := core.Message{Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "question"}}}
	for i := 0; i < 1000; i++ {
		turn := core.NewTurnID()
		events = append(events,
			core.SessionEvent{Type: core.TypeMessageUser, Turn: turn, Payload: rawJSON(core.MessageData{Message: user})},
			core.SessionEvent{Type: core.TypeTurnStarted, Turn: turn, Payload: rawJSON(core.TurnStartedData{Model: "bench-model", Mode: "auto"})},
			core.SessionEvent{Type: core.TypeMessageAssistant, Turn: turn, Payload: rawJSON(core.MessageData{Message: core.Message{
				Role: core.RoleAssistant, Parts: []core.Part{{Kind: core.PartText, Text: "answer"}},
			}})},
			core.SessionEvent{Type: core.TypeTurnEnded, Turn: turn, Payload: rawJSON(core.TurnEndedData{Status: "completed"})},
		)
	}
	if err := mem.Append(context.Background(), id, events); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		actor, err := session.NewActor(context.Background(), session.ActorDeps{Log: mem, Model: "bench-model"}, id)
		if err != nil {
			b.Fatal(err)
		}
		actor.Close()
	}
}

func BenchmarkEventAppend(b *testing.B) {
	mem := store.NewMemory()
	deps := session.ActorDeps{Log: mem, Model: "bench-model"}
	id := core.NewSessionID()
	actor, err := session.NewActor(context.Background(), deps, id)
	if err != nil {
		b.Fatal(err)
	}
	event := core.SessionEvent{Type: core.TypeMessageUser, Payload: rawJSON(core.MessageData{Message: core.Message{
		Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "tick"}},
	}})}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%8192 == 0 && i > 0 {
			b.StopTimer()
			actor.Close()
			id = core.NewSessionID()
			actor, err = session.NewActor(context.Background(), deps, id)
			if err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
		}
		_ = actor.Append(context.Background(), event)
	}
	b.StopTimer()
	actor.Close()
}

func BenchmarkFork1000(b *testing.B) {
	mem, id, _ := benchSeededLog(b, 1000)
	actor, err := session.NewActor(context.Background(), session.ActorDeps{Log: mem, Model: "bench-model"}, id)
	if err != nil {
		b.Fatal(err)
	}
	defer actor.Close()
	head, err := mem.Head(context.Background(), id)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fork, err := actor.Fork(context.Background(), head)
		if err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		fork.Close()
		_ = mem.Delete(context.Background(), fork.ID())
		b.StartTimer()
	}
}

func BenchmarkConcurrentTurns8(b *testing.B) {
	provider := newProvider(say("ok"))
	provider.noCapture = true
	harnesses := make([]*agentHarness, 8)
	for i := range harnesses {
		harnesses[i] = newAgentHarness(b, agentOptions{provider: provider})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		for _, h := range harnesses {
			h.freshSession()
		}
		b.StartTimer()
		for _, h := range harnesses {
			if err := h.actor.Submit(context.Background(), session.TurnInput{
				Text: "concurrent turn", Mode: "auto", Workspace: h.root,
			}); err != nil {
				b.Fatal(err)
			}
		}
		for _, h := range harnesses {
			h.waitTurn(0)
		}
	}
}

// ------------------------------------------------------------ policy/process

func BenchmarkSchemaValidate(b *testing.B) {
	registry := tool.NewRegistry()
	if err := tools.Register(registry); err != nil {
		b.Fatal(err)
	}
	set := tool.Resolve(registry, nil, nil)
	var read tool.Entry
	for _, entry := range set.Entries {
		if string(entry.Canonical) == "builtin/fs/read" {
			read = entry
		}
	}
	args := json.RawMessage(`{"file_path":"/tmp/example.go","offset":10,"limit":50}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := tool.ValidateSchema(read.Spec.Schema, args); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPolicyDecide(b *testing.B) {
	bounds := policy.Boundaries{WorkspaceRoot: b.TempDir()}
	plan := tool.Plan{Effects: tool.EffectWrite, Targets: []tool.Target{
		{Kind: tool.TargetPath, Value: "src/main.go"},
	}}
	rules := []policy.Rule{
		{ID: "allow-src", Text: "write(src/**)", Action: policy.ActionAllow},
		{ID: "ask-docs", Text: "write(docs/**)", Action: policy.ActionAsk},
	}
	input := policy.Input{Mode: policy.ModeAutoEdit, ToolName: "write", Plan: plan, Rules: rules, Bounds: bounds}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if verdict := policy.Decide(input); verdict.Decision != policy.Allow {
			b.Fatalf("decision %s", verdict.Decision)
		}
	}
}

func BenchmarkResolveToolSet50(b *testing.B) {
	registry := tool.NewRegistry()
	for i := 0; i < 50; i++ {
		id := tool.ID(fmt.Sprintf("plugin/bench/tool_%02d", i))
		_ = registry.Add(tool.Func{S: tool.Spec{
			ID: id, Title: "t", Description: "bench tool",
			Schema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if set := tool.Resolve(registry, nil, nil); len(set.Entries) != 50 {
			b.Fatalf("resolved %d tools", len(set.Entries))
		}
	}
}

func BenchmarkToolSearch(b *testing.B) {
	entries := make([]tool.Entry, 0, 60)
	for i := 0; i < 60; i++ {
		id := tool.ID(fmt.Sprintf("plugin/bench/search_%02d", i))
		entries = append(entries, tool.Entry{
			Canonical: id, Model: fmt.Sprintf("search_%02d", i), Deferred: true,
			Spec: tool.Spec{ID: id, Description: "deferred search target " + string(id)},
		})
	}
	set := tool.NewToolSet(entries)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if found := set.Search("search_42", 12); len(found) != 1 {
			b.Fatalf("found %d", len(found))
		}
	}
}

func BenchmarkShellForeground(b *testing.B) {
	f := newFixture(b, fixtureOptions{})
	command := "printf 'x\\n'"
	if runtime.GOOS == "windows" {
		command = "Write-Output 'x'"
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.call("builtin/tools/shell", map[string]any{"command": command})
	}
}

func BenchmarkJSONEncodeEvent(b *testing.B) {
	event := core.SessionEvent{
		Type: core.TypeMessageAssistant,
		Payload: rawJSON(core.MessageData{Message: core.Message{
			Role: core.RoleAssistant,
			Parts: []core.Part{
				{Kind: core.PartText, Text: strings.Repeat("answer ", 50)},
				{Kind: core.PartToolCall, Call: &core.ToolCall{
					ID: core.NewCallID(), Name: "read", Args: json.RawMessage(`{"file_path":"main.go"}`),
				}},
			},
		}}),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		data, err := json.Marshal(event)
		if err != nil || len(data) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkTokenEstimate1MB(b *testing.B) {
	messages := []core.Message{{Role: core.RoleUser, Parts: []core.Part{{
		Kind: core.PartText, Text: strings.Repeat("abcdefghij", 100_000),
	}}}}
	b.SetBytes(1 << 20)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if n := prompt.Estimate(messages); n <= 0 {
			b.Fatal("empty estimate")
		}
	}
}
