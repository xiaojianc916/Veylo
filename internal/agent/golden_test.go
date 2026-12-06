package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poietica/internal/agent"
	"poietica/internal/agent/core"
	"poietica/internal/agent/llm"
	"poietica/internal/agent/policy"
	"poietica/internal/agent/session"
	"poietica/internal/agent/store"
	"poietica/internal/agent/tool"
	"poietica/internal/agent/tools"
)

// TestGoldenTurn compares the durable event trajectory of one write/tool turn
// with a checked-in golden file. Update it with GOLDEN_UPDATE=1 after an
// intentional change, then read the diff: IDs, timestamps and absolute paths
// are normalized, so every remaining difference is behaviour.
func TestGoldenTurn(t *testing.T) {
	provider := &fakeProvider{scripts: [][]llm.Chunk{
		{
			{Kind: llm.StreamText, Text: "calling the tool"},
			{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "write", Args: `{"path":"out.txt","content":"hello"}`}},
		},
		{{Kind: llm.StreamText, Text: "done"}},
	}}
	registry := tool.NewRegistry()
	if err := tools.Register(registry); err != nil {
		t.Fatal(err)
	}
	mem := store.NewMemory()
	root := t.TempDir()
	rt := agent.NewRuntime(agent.Config{
		Provider: provider,
		Model:    llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048},
		System:   "test system",
		Bounds:   policy.Boundaries{WorkspaceRoot: root},
		MaxSteps: 10,
	}, agent.Deps{
		Log: mem, Drafts: mem.Drafts(), Blobs: mem.Blobs(), Tools: registry,
		Interact: core.HeadlessInteractor{},
	})
	id := core.NewSessionID()
	sess, err := rt.Open(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Submit(context.Background(), session.TurnInput{Text: "write a file", Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && sess.Snapshot().Running {
		time.Sleep(2 * time.Millisecond)
	}
	if sess.Snapshot().Running {
		t.Fatal("turn did not finish")
	}
	events, err := mem.Read(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := trajectory(events, root)
	path := filepath.Join("testdata", "golden_turn.txt")
	want, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		want = nil
	}
	if os.Getenv("GOLDEN_UPDATE") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Log("golden updated")
		return
	}
	if strings.TrimSpace(string(want)) != strings.TrimSpace(got) {
		t.Fatalf("trajectory changed\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}

// trajectory renders the events that describe what the agent did. Streaming
// events never reach the log; ids, timestamps and template paths are dropped
// so the golden file stays readable.
func trajectory(events []core.SessionEvent, root string) string {
	var b strings.Builder
	for _, e := range events {
		switch e.Type {
		case core.TypeSessionCreated:
			fmt.Fprintf(&b, "session.created\n")
		case core.TypeTurnStarted:
			d := decode[core.TurnStartedData](e)
			fmt.Fprintf(&b, "turn.started model=%s mode=%s toolset=%s\n", d.Model, d.Mode, d.Toolset)
		case core.TypeMessageUser:
			d := decode[core.MessageData](e)
			fmt.Fprintf(&b, "message.user text=%s\n", normalize(messageText(d.Message), root))
		case core.TypeMessageAssistant:
			d := decode[core.MessageData](e)
			fmt.Fprintf(&b, "message.assistant text=%s%s\n", normalize(messageText(d.Message), root), callsOf(d.Message))
		case core.TypeToolDecided:
			d := decode[core.ToolDecidedData](e)
			fmt.Fprintf(&b, "tool.decided name=%s mode=%s decision=%s source=%s\n", d.Name, d.Mode, d.Decision, d.Source)
		case core.TypeToolStarted:
			d := decode[core.ToolStartedData](e)
			fmt.Fprintf(&b, "tool.started name=%s\n", d.Name)
		case core.TypeToolFinished:
			d := decode[core.ToolFinishedData](e)
			result := ""
			if d.Result != nil {
				result = " result=" + normalize(messageText(d.Result.Message), root)
			}
			fmt.Fprintf(&b, "tool.finished name=%s status=%s executed=%s%s\n", d.Name, d.Status, d.Executed, result)
		case core.TypeTurnEnded:
			d := decode[core.TurnEndedData](e)
			fmt.Fprintf(&b, "turn.ended status=%s\n", d.Status)
		case core.TypeCompactMicro:
			d := decode[core.CompactMicroData](e)
			fmt.Fprintf(&b, "compact.micro calls=%d\n", d.Calls)
		case core.TypeCompactBoundary:
			fmt.Fprintf(&b, "compact.boundary\n")
		case core.TypeInteractionRequested:
			d := decode[core.InteractionRequestedData](e)
			fmt.Fprintf(&b, "interaction.requested kind=%s\n", d.Interaction.Kind)
		case core.TypeInteractionResolved:
			d := decode[core.InteractionResolvedData](e)
			fmt.Fprintf(&b, "interaction.resolved by=%s\n", d.By)
		}
	}
	return b.String()
}

// decode unmarshals an event payload, ignoring errors: the trajectory test
// fails on a missing line rather than on payload details.
func decode[T any](e core.SessionEvent) T {
	v, _ := core.DecodeEventPayload[T](e)
	return v
}

func messageText(m core.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Kind == core.PartText {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// callsOf renders the tool calls of a message with their arguments, in order.
func callsOf(m core.Message) string {
	var out []string
	for _, p := range m.Parts {
		if p.Kind != core.PartToolCall || p.Call == nil {
			continue
		}
		args := string(p.Call.Args)
		var v any
		if json.Unmarshal(p.Call.Args, &v) == nil {
			normalized, _ := json.Marshal(v)
			args = string(normalized)
		}
		out = append(out, fmt.Sprintf("%s(%s)", p.Call.Name, args))
	}
	if len(out) == 0 {
		return ""
	}
	return " calls=" + strings.Join(out, ",")
}

func normalize(s, root string) string {
	s = strings.ReplaceAll(s, root, "<ws>")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\n", "\\n")
}
