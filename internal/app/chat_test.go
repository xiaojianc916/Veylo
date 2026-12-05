package app

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"poietica/internal/agent/core"
	"poietica/internal/agent/llm"
)

// scriptedStream is a fake model response.
type scriptedStream struct {
	chunks []llm.Chunk
	pos    int
}

func (s *scriptedStream) Recv() (llm.Chunk, error) {
	if s.pos >= len(s.chunks) {
		return llm.Chunk{}, io.EOF
	}
	chunk := s.chunks[s.pos]
	s.pos++
	return chunk, nil
}

func (s *scriptedStream) Close() error { return nil }

type chatProvider struct{ replies []string }

func (p *chatProvider) Family() llm.Family { return core.FamilyOpenAIChat }

func (p *chatProvider) Models(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "fake"}}, nil
}

func (p *chatProvider) Stream(context.Context, llm.Request) (llm.Stream, error) {
	text := "reply"
	if len(p.replies) > 0 {
		text = p.replies[0]
		p.replies = p.replies[1:]
	}
	return &scriptedStream{chunks: []llm.Chunk{{Kind: llm.StreamText, Text: text}}}, nil
}

func TestChatHomeUsesTheNewRuntime(t *testing.T) {
	a := newTestApp(t)
	if a.conv == nil {
		t.Fatal("conversation module was not initialized")
	}
	a.router.Push("/chat")
	tt := ui.NewTester(a.View(), 1200, 800)
	if !tt.HasText("开始新的对话") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	// The default test profile has no API key, so the page explains what is
	// missing instead of failing later.
	if !tt.HasText("请先在设置 → 模型中填写 API Key") {
		t.Fatalf("missing credential hint: %q", tt.Texts())
	}
}

func TestSendingOnTheNewSurfaceCreatesAThread(t *testing.T) {
	a := newTestApp(t)
	provider := &chatProvider{replies: []string{"reply from the new runtime"}}
	a.chatProviderOverride = func() (llm.Provider, llm.ModelInfo, error) {
		return provider, llm.ModelInfo{ID: "fake", ContextWindow: 100000, MaxOutput: 2048}, nil
	}
	a.router.Push("/chat")
	a.sendChat("hello new engine")

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		msgs := a.chatView.Projection.Messages
		if len(msgs) >= 2 && !a.chatView.Projection.Running && messageText(msgs[1]) == "reply from the new runtime" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	a.reloadConvThreads()
	if len(a.convThreads) != 1 {
		t.Fatalf("conversation threads = %d", len(a.convThreads))
	}
	if a.chatView.Thread != a.convThreads[0].ID {
		t.Fatalf("open thread = %q, want %q", a.chatView.Thread, a.convThreads[0].ID)
	}
	if got := len(a.chatView.Projection.Messages); got < 2 {
		t.Fatalf("messages = %d", got)
	}

	a.router.Push("/chat/" + string(a.convThreads[0].ID))
	tt := ui.NewTester(a.View(), 1200, 800)
	for _, want := range []string{"hello new engine", "reply from the new runtime"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	// The sidebar lists the thread under the new-engine section.
	a.router.Push("/")
	tt = ui.NewTester(a.View(), 1200, 800)
	if !tt.HasText("新引擎会话") || !tt.HasText("hello new engine") {
		t.Fatalf("sidebar texts = %q", tt.Texts())
	}
}

func messageText(m core.Message) string {
	out := ""
	for _, p := range m.Parts {
		if p.Kind == core.PartText {
			out += p.Text
		}
	}
	return out
}
