package compact

import (
	"context"
	"strings"
	"testing"

	"poietica/internal/agent/providers"
)

type stubSummarizer struct {
	text string
	err  error
}

func (s stubSummarizer) Summarize(context.Context, string, string) (string, error) {
	return s.text, s.err
}

func TestMicrocompactKeepsRecentResults(t *testing.T) {
	var msgs []providers.Message
	for i := 0; i < 8; i++ {
		msgs = append(msgs, providers.Message{Role: "tool", Content: strings.Repeat("x", 2000), ToolCallID: "c" + string(rune('0'+i)), Name: "read_file"})
	}
	out, cleared, kept := Microcompact(msgs, 3)
	if len(cleared) != 5 || len(kept) != 3 {
		t.Fatalf("cleared=%d kept=%d", len(cleared), len(kept))
	}
	for i := 0; i < 5; i++ {
		if !strings.Contains(out[i].Content, "compacted") {
			t.Fatalf("result %d not compacted: %q", i, out[i].Content)
		}
	}
	if !strings.Contains(out[7].Content, "xxxx") {
		t.Fatal("newest result should be verbatim")
	}
}

func TestCompactCreatesBoundaryAndKeepsRecentTurns(t *testing.T) {
	var msgs []providers.Message
	for i := 0; i < 10; i++ {
		msgs = append(msgs, providers.Message{Role: "user", Content: strings.Repeat("u", 1200)})
		msgs = append(msgs, providers.Message{Role: "assistant", Content: strings.Repeat("a", 1200)})
	}
	cfg := DefaultConfig()
	cfg.PreserveRecentMessages = 4
	svc := New(cfg, stubSummarizer{text: "<analysis>draft</analysis><summary>The user asked for a refactor. Next: run tests.</summary>"})
	res, err := svc.Compact(context.Background(), "sess", "turn", msgs, 6000, TriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Compacted || res.Boundary == nil {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(res.Summary, "refactor") || strings.Contains(res.Summary, "analysis") {
		t.Fatalf("summary = %q", res.Summary)
	}
	if res.TokensAfter >= res.TokensBefore {
		t.Fatalf("tokens %d -> %d", res.TokensBefore, res.TokensAfter)
	}
	if len(res.Messages) == 0 || !strings.HasPrefix(res.Messages[0].Content, SummaryPrefix) {
		t.Fatalf("messages = %+v", res.Messages[:1])
	}
	if res.Messages[1].Role != "user" {
		t.Fatalf("kept conversation starts with %s", res.Messages[1].Role)
	}
}

func TestCleanSummaryRejectsToolCallWithoutSummary(t *testing.T) {
	if got := CleanSummary("Let me read the file first.", true); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := CleanSummary("plain report", false); got != "plain report" {
		t.Fatalf("got %q", got)
	}
}

func TestShouldCompact(t *testing.T) {
	cfg := DefaultConfig()
	if !ShouldCompact(90000, 100000, cfg) {
		t.Fatal("expected compaction at 90%")
	}
	if ShouldCompact(10000, 100000, cfg) {
		t.Fatal("did not expect compaction at 10%")
	}
}

type retrySummarizer struct {
	calls int
}

func (s *retrySummarizer) Summarize(context.Context, string, string) (string, error) {
	s.calls++
	if s.calls == 1 {
		return "", nil
	}
	return "<summary>second try</summary>", nil
}

func TestAutoCompactRetriesEmptySummary(t *testing.T) {
	var msgs []providers.Message
	for i := 0; i < 12; i++ {
		msgs = append(msgs, providers.Message{Role: "user", Content: strings.Repeat("u", 2000)})
	}
	cfg := DefaultConfig()
	cfg.PreserveRecentMessages = 2
	cfg.SummaryAttempts = 3
	sum := &retrySummarizer{}
	svc := New(cfg, sum)
	res, err := svc.Compact(context.Background(), "s", "t", msgs, 1000, TriggerAuto)
	if err != nil {
		t.Fatal(err)
	}
	if sum.calls != 2 {
		t.Fatalf("calls = %d", sum.calls)
	}
	if res.Summary != "second try" {
		t.Fatalf("summary = %q", res.Summary)
	}
}
