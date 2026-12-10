package agentbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/llm/openai"
)

// TestLiveCapabilities runs the same harness against a real
// OpenAI-compatible endpoint. It is opt-in so the default result stays
// reproducible:
//
//	VEYLO_BENCH_LIVE=1 \
//	VEYLO_BENCH_BASE_URL=https://api.openai.com/v1 \
//	VEYLO_BENCH_API_KEY=sk-... \
//	VEYLO_BENCH_MODEL=gpt-4o-mini \
//	go test ./internal/agentbench -run '^TestLiveCapabilities$' -v -count=1
//
// The tests are task-shaped, not exact-output-shaped: a pass means the model
// finished the task through the agent's tools, not that it phrased it
// identically.
func TestLiveCapabilities(t *testing.T) {
	if os.Getenv("VEYLO_BENCH_LIVE") != "1" {
		t.Skip("set VEYLO_BENCH_LIVE=1 with credentials to run the live model pass")
	}
	baseURL := strings.TrimRight(os.Getenv("VEYLO_BENCH_BASE_URL"), "/")
	apiKey := os.Getenv("VEYLO_BENCH_API_KEY")
	modelID := os.Getenv("VEYLO_BENCH_MODEL")
	if baseURL == "" || apiKey == "" || modelID == "" {
		t.Fatal("VEYLO_BENCH_BASE_URL, VEYLO_BENCH_API_KEY and VEYLO_BENCH_MODEL are required")
	}
	info := llm.ModelInfo{
		ID: modelID, Family: core.FamilyOpenAIChat, DisplayName: modelID,
		ContextWindow: 128_000, MaxOutput: 4096,
		Caps: llm.Caps{Tools: true, ParallelTools: true},
	}
	provider := openai.New(openai.Config{
		BaseURL: baseURL, APIKey: apiKey,
		Models: []llm.ModelInfo{info},
	})

	cases := []struct {
		id    string
		title string
		run   func(*testing.T, *agentHarness) string
	}{
		{
			id: "live.read-and-report", title: "读取文件并回报内容",
			run: func(t *testing.T, h *agentHarness) string {
				writeWorkspaceFile(t, h.root, "code.txt", "BENCH-CODE-42\n")
				out := h.submit("Read code.txt with the read tool and reply with the secret code exactly.", "auto")
				requireContains(t, out.assistantText(), "BENCH-CODE-42")
				requireContains(t, out.toolText(t, "read"), "BENCH-CODE-42")
				return "read the file and reported the code"
			},
		},
		{
			id: "live.create-file", title: "按指示创建文件",
			run: func(t *testing.T, h *agentHarness) string {
				out := h.submit("Create hello.txt containing exactly: hello benchmark", "auto")
				requireEq(t, out.status(), "completed")
				got := strings.TrimSpace(mustReadWorkspaceFile(t, h.root, "hello.txt"))
				requireEq(t, got, "hello benchmark")
				return "write tool created the exact content"
			},
		},
		{
			id: "live.read-edit", title: "读后编辑",
			run: func(t *testing.T, h *agentHarness) string {
				writeWorkspaceFile(t, h.root, "config.txt", "setting = old\n")
				out := h.submit("Read config.txt, then change 'old' to 'new' using the edit tool.", "auto")
				requireEq(t, out.status(), "completed")
				requireContains(t, mustReadWorkspaceFile(t, h.root, "config.txt"), "new")
				return "read-before-edit succeeded on the first try"
			},
		},
	}

	var results []CaseResult
	started := time.Now()
	for _, c := range cases {
		c := c
		t.Run(c.id, func(t *testing.T) {
			start := time.Now()
			h := newAgentHarness(t, agentOptions{
				llmProvider: provider,
				model:       info,
				timeout:     3 * time.Minute,
			})
			detail := runCase(t, func(t *testing.T) string { return c.run(t, h) })
			if t.Failed() {
				return
			}
			results = append(results, CaseResult{
				ID: c.id, Category: "live", Ref: RefZCode, Title: c.title, Weight: 1,
				Status: "pass", Detail: detail,
				Duration: float64(time.Since(start).Microseconds()) / 1000,
				Metrics:  map[string]float64{"turns": 1},
			})
		})
	}
	if out := os.Getenv("AGENT_BENCH_OUT"); out != "" {
		if err := os.MkdirAll(out, 0o755); err == nil {
			data, _ := json.MarshalIndent(map[string]any{
				"model":     modelID,
				"suite":     SuiteVersion,
				"generated": time.Now().UTC(),
				"duration":  float64(time.Since(started).Microseconds()) / 1000,
				"cases":     results,
			}, "", "  ")
			_ = os.WriteFile(filepath.Join(out, "live.json"), data, 0o644)
		}
	}
}
