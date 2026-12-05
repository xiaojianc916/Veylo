package agent_test

import (
	"context"
	"io"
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

type fakeProvider struct {
	calls   int
	scripts [][]llm.Chunk
}

func (p *fakeProvider) Family() llm.Family { return core.FamilyOpenAIChat }

func (p *fakeProvider) Models(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "fake"}}, nil
}

func (p *fakeProvider) Stream(context.Context, llm.Request) (llm.Stream, error) {
	idx := p.calls
	if idx >= len(p.scripts) {
		idx = len(p.scripts) - 1
	}
	p.calls++
	return &fakeStream{chunks: p.scripts[idx]}, nil
}

type fakeStream struct {
	chunks []llm.Chunk
	pos    int
}

func (s *fakeStream) Recv() (llm.Chunk, error) {
	if s.pos >= len(s.chunks) {
		return llm.Chunk{}, io.EOF
	}
	chunk := s.chunks[s.pos]
	s.pos++
	return chunk, nil
}

func (s *fakeStream) Close() error { return nil }

func TestRuntimeRunsATurn(t *testing.T) {
	provider := &fakeProvider{scripts: [][]llm.Chunk{
		{
			{Kind: llm.StreamText, Text: "calling the tool"},
			{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "write", Args: `{"path":"out.txt","content":"hello"}`}},
		},
		{{Kind: llm.StreamText, Text: "done"}},
	}}
	registry := tool.NewRegistry()
	if err := tools.Register(registry); err != nil {
		t.Fatalf("register tools: %v", err)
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
	sess, err := rt.Open(context.Background(), core.NewSessionID())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sess.Close()
	if err := sess.Submit(context.Background(), session.TurnInput{Text: "write a file", Mode: "auto"}); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && sess.Snapshot().Running {
		time.Sleep(2 * time.Millisecond)
	}
	snap := sess.Snapshot()
	if snap.Running {
		t.Fatal("turn did not finish")
	}
	if len(snap.Messages) < 3 {
		t.Fatalf("messages = %+v", snap.Messages)
	}
	last := snap.Messages[len(snap.Messages)-1]
	if last.Parts[0].Text != "done" {
		t.Fatalf("last message = %+v", last)
	}
	// The tool ran through the whole pipeline: policy allowed the write in
	// auto mode, and the result is paired with the call.
	foundResult := false
	for _, m := range snap.Messages {
		for _, part := range m.Parts {
			if part.Kind == core.PartToolResult {
				foundResult = true
			}
		}
	}
	if !foundResult {
		t.Fatal("no tool result in the transcript")
	}
	if provider.calls != 2 {
		t.Fatalf("provider calls = %d", provider.calls)
	}
}
