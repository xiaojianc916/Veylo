package agentbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/prompt"
	"veylo/internal/agent/tool"
)

// TestMalformedArgsChild is the subprocess body for
// stream.malformed-tool-args. It skips unless the parent enables it.
func TestMalformedArgsChild(t *testing.T) {
	if os.Getenv("AGENTBENCH_MALFORMED_CHILD") != "1" {
		t.Skip("subprocess helper")
	}
	h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
		{
			llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "write", Args: `{"file_path":`}},
			doneChunk("tool_use"),
		},
		say("done"),
	}})
	out := h.submit("bad args", "auto")
	requireEq(t, out.status(), "completed")
	if _, err := readWorkspaceFile(t, h.root, "a.txt"); err == nil {
		failCase("malformed arguments produced a file")
	}
	finished := out.toolFinished(t)
	requireEq(t, len(finished), 1)
	requireEq(t, finished[0].Status, "error")
	// The call must still exist in history, otherwise the result is an orphan
	// and a resumed model sees a different conversation.
	callPresent := false
	for _, m := range out.proj.Messages {
		for _, p := range m.Parts {
			if p.Kind == core.PartToolCall && p.Call != nil && p.Call.Name == "write" {
				callPresent = true
			}
		}
	}
	require(t, callPresent, "the assistant tool call was dropped from history; the event payload was nil because the streamed arguments were not valid JSON")
	assertTurnProtocol(t, out.events)
	if err := os.WriteFile(os.Getenv("AGENTBENCH_MALFORMED_MARKER"), []byte("ok"), 0o644); err != nil {
		failCase("%v", err)
	}
}

func streamCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "stream.text-aggregation", Category: "stream", Ref: RefZCode,
			Title: "流式文本片段聚合成一条消息", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{{
					textChunk("Hello "), textChunk("wor"), textChunk("ld"),
					usageChunk(12, 3), doneChunk("stop"),
				}}})
				out := h.submit("say hello", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, out.assistantText(), "Hello world")
				requireEq(t, len(out.ofType(core.TypeMessageAssistant)), 1)
				requireEq(t, out.proj.Usage.InputTokens, 12)
				requireEq(t, out.proj.Usage.OutputTokens, 3)
				requireEq(t, h.provider.requestCount(), 1)
				if live := h.actor.Live(); live != nil {
					failCase("live state survived a finished turn: %+v", live)
				}
				return "3 text chunks + usage merged into one message"
			},
		},
		{
			ID: "stream.reasoning-separated", Category: "stream", Ref: RefZCode,
			Title: "推理流与正文分流", Weight: 1,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{{
					reasoningChunk("think "), reasoningChunk("hard"),
					textChunk("answer"), doneChunk("stop"),
				}}})
				out := h.submit("think", "auto")
				requireEq(t, out.status(), "completed")
				var reasoning, answer string
				for _, m := range out.proj.Messages {
					if m.Role != core.RoleAssistant {
						continue
					}
					for _, p := range m.Parts {
						switch p.Kind {
						case core.PartReasoning:
							reasoning += p.Text
						case core.PartText:
							answer += p.Text
						}
					}
				}
				requireEq(t, reasoning, "think hard")
				requireEq(t, answer, "answer")
				return "reasoning parts stay separate from visible text"
			},
		},
		{
			ID: "stream.tool-arg-deltas", Category: "stream", Ref: RefZCode,
			Title: "工具参数按 index 分片聚合", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					{
						llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "write", Args: `{"file_path":"a.txt",`}},
						llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Args: `"content":"hi"}`}},
						doneChunk("tool_use"),
					},
					say("done"),
				}})
				out := h.submit("write it", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, mustReadWorkspaceFile(t, h.root, "a.txt"), "hi")
				requireEq(t, h.provider.requestCount(), 2)
				finished := out.toolFinished(t)
				requireEq(t, len(finished), 1)
				requireEq(t, finished[0].Status, "ok")
				return "split arguments reassembled and executed once"
			},
		},
		{
			ID: "stream.empty-response", Category: "stream", Ref: RefCore,
			Title: "空响应被判为失败而不是空回复", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{{}}})
				out := h.submit("say nothing", "auto")
				requireEq(t, out.status(), "failed")
				requireContains(t, out.proj.TurnReason, "empty response")
				requireEq(t, len(out.ofType(core.TypeMessageAssistant)), 0)
				return "empty stream fails the turn with no assistant message"
			},
		},
		{
			ID: "stream.length-continuation", Category: "stream", Ref: RefZCode,
			Title: "输出被截断时自动续写", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					{textChunk("part1 "), doneChunk("length")},
					{textChunk("part2"), doneChunk("stop")},
				}})
				out := h.submit("long answer", "auto")
				requireEq(t, h.provider.requestCount(), 2)
				requireContains(t, out.assistantText(), "part1")
				requireContains(t, out.assistantText(), "part2")
				requireContains(t, strings.Join(out.reminders(), "\n"), "cut off")
				return "finish_reason=length continued once and joined both halves"
			},
		},
		{
			ID: "stream.multi-step", Category: "stream", Ref: RefBoth,
			Title: "工具→模型→工具→回答的多步回合", Weight: 3,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("read", `{"file_path":"in.txt"}`)),
					toolStep(callChunk("write", `{"file_path":"out.txt","content":"copied"}`)),
					say("finished"),
				}})
				writeWorkspaceFile(t, h.root, "in.txt", "source text")
				out := h.submit("copy the file", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, h.provider.requestCount(), 3)
				requireContains(t, out.toolText(t, "read"), "source text")
				requireEq(t, mustReadWorkspaceFile(t, h.root, "out.txt"), "copied")
				requireEq(t, len(out.toolFinished(t)), 2)
				requireContains(t, out.assistantText(), "finished")
				return "3 model calls, 2 tool calls, final answer"
			},
		},
		{
			ID: "stream.usage-accounting", Category: "stream", Ref: RefZCode,
			Title: "跨步 token 用量累加", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					{
						callChunk("glob", `{"pattern":"*.md"}`),
						usageChunk(10, 5), doneChunk("tool_use"),
					},
					{textChunk("ok"), usageChunk(20, 7), doneChunk("stop")},
				}})
				out := h.submit("count", "auto")
				requireEq(t, out.proj.Usage.InputTokens, 30)
				requireEq(t, out.proj.Usage.OutputTokens, 12)
				var ended core.TurnEndedData
				raw := out.ofType(core.TypeTurnEnded)[0].Payload
				if err := json.Unmarshal(raw, &ended); err != nil {
					failCase("%v", err)
				}
				requireEq(t, ended.Usage.InputTokens, 30)
				return "usage from both steps is accumulated in the projection and turn.ended"
			},
		},
		{
			ID: "stream.retry-before-content", Category: "stream", Ref: RefZCode,
			Title: "首个事件前的失败自动重试", Weight: 2,
			Run: func(t *testing.T) string {
				provider := newProvider(say("recovered"))
				provider.failFirst = 1
				h := newAgentHarness(t, agentOptions{provider: provider})
				out := h.submit("retry", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, h.provider.requestCount(), 2)
				requireEq(t, out.assistantText(), "recovered")
				return "one retryable 503 retried once before any content"
			},
		},
		{
			ID: "stream.midstream-error", Category: "stream", Ref: RefZCode,
			Title: "流中断保留部分文本且不重试", Weight: 2,
			Run: func(t *testing.T) string {
				provider := newProvider([]llm.Chunk{textChunk("partial")})
				provider.midFailAfter = 1
				provider.midErr = errors.New("socket reset")
				h := newAgentHarness(t, agentOptions{provider: provider})
				out := h.submit("stream", "auto")
				requireEq(t, out.status(), "failed")
				requireEq(t, h.provider.requestCount(), 1)
				requireContains(t, out.assistantText(), "partial")
				requireContains(t, out.assistantText(), "[stream interrupted]")
				require(t, out.proj.Messages[len(out.proj.Messages)-1].Truncated,
					"the partial assistant message should be marked Truncated")
				return "content already seen → no retry; partial answer kept and marked truncated"
			},
		},
		{
			ID: "stream.cancel-preserves-partial", Category: "stream", Ref: RefBoth,
			Title: "取消保留部分回答", Weight: 3,
			Run: func(t *testing.T) string {
				provider := newProvider([]llm.Chunk{
					textChunk("a"), textChunk("b"), textChunk("c"), textChunk("d"),
				})
				provider.chunkDelay = 10 * time.Millisecond
				provider.started = make(chan struct{})
				h := newAgentHarness(t, agentOptions{provider: provider})
				go func() {
					<-provider.started
					time.Sleep(25 * time.Millisecond)
					h.actor.Cancel("benchmark cancel")
				}()
				out := h.submit("cancel me", "auto")
				requireEq(t, out.status(), "cancelled")
				var assistant core.Message
				found := false
				for _, m := range out.proj.Messages {
					if m.Role == core.RoleAssistant {
						assistant, found = m, true
					}
				}
				require(t, found, "a cancelled turn should keep its partial assistant message")
				require(t, assistant.Truncated, "the partial message should be marked Truncated")
				requireEq(t, len(out.ofType(core.TypeTurnEnded)), 1)
				return "cancel mid-stream keeps partial text, ends exactly once"
			},
		},
		{
			ID: "stream.max-steps", Category: "stream", Ref: RefZCode,
			Title: "达到步数上限时停止并说明原因", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{
					maxSteps: 1,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("glob", `{"pattern":"*.go"}`)),
						say("should not run"),
					},
				})
				out := h.submit("loop", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, out.proj.TurnReason, "step_limit")
				requireEq(t, h.provider.requestCount(), 1)
				return "MaxSteps=1 stopped after the first model step with reason step_limit"
			},
		},
		{
			ID: "stream.malformed-tool-args", Category: "stream", Ref: RefCore,
			Title: "畸形工具参数不崩溃且历史不丢失", Weight: 3,
			Run: func(t *testing.T) string {
				// The turn runs in its own process: a crash there must not take
				// the whole benchmark down, and the parent needs the exit code
				// to record it as the finding it is.
				marker := filepath.Join(t.TempDir(), "ok")
				cmd := exec.Command(os.Args[0], "-test.run=^TestMalformedArgsChild$", "-test.count=1")
				cmd.Env = append(os.Environ(),
					"AGENTBENCH_MALFORMED_CHILD=1",
					"AGENTBENCH_MALFORMED_MARKER="+marker,
				)
				output, err := cmd.CombinedOutput()
				if err != nil {
					tail := string(output)
					if len(tail) > 2000 {
						tail = tail[len(tail)-2000:]
					}
					failCase("streamed tool arguments that are not valid JSON crashed the turn process: %v\n%s", err, tail)
				}
				if _, err := os.Stat(marker); err != nil {
					failCase("child finished without its checks: %v\n%s", err, output)
				}
				return "invalid JSON args fail closed, history stays paired, and the process survives"
			},
		},
		{
			ID: "session.steer-at-step-boundary", Category: "session", Ref: RefBoth,
			Title: "运行中插话在下一步生效", Weight: 2,
			Run: func(t *testing.T) string {
				provider := newProvider(
					toolStep(callChunk("glob", `{"pattern":"*.go"}`)),
					say("done"),
				)
				var steered bool
				var h *agentHarness
				provider.onStream = func(llm.Request) {
					if !steered {
						steered = true
						_ = h.actor.Steer(context.Background(), "focus on the failing test")
					}
				}
				h = newAgentHarness(t, agentOptions{provider: provider})
				out := h.submit("work", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, h.provider.requestCount(), 2)
				var found bool
				for _, m := range h.provider.request(1).Messages {
					for _, p := range m.Parts {
						if strings.Contains(p.Text, "focus on the failing test") {
							found = true
						}
					}
				}
				require(t, found, "steering text was not sent on the next model call")
				return "steer queued during step 1 was injected at step 2"
			},
		},
	}
}

func promptCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "prompt.sections", Category: "prompt", Ref: RefZCode,
			Title: "系统提示分区与日期提醒", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{say("ok")}})
				writeWorkspaceFile(t, h.root, ".git/HEAD", "ref: refs/heads/main\n")
				out := h.submit("hello", "auto")
				requireEq(t, out.status(), "completed")
				req := h.provider.lastRequest()
				for _, want := range []string{"# Environment", "# Model", "# Context management"} {
					requireContains(t, req.System, want)
				}
				// Git state moves every turn, so it belongs after the history
				// instead of in the provider-cached system prefix.
				requireNotContains(t, req.System, "# gitStatus")
				last := req.Messages[len(req.Messages)-1]
				for _, want := range []string{"# gitStatus", "# Current date", "Today's date is"} {
					requireContains(t, last.Parts[0].Text, want)
				}
				return "stable environment/model/context prefix plus dynamic git and date blocks"
			},
		},
		{
			ID: "prompt.tools-sorted", Category: "prompt", Ref: RefZCode,
			Title: "工具 schema 按名字稳定排序", Weight: 1,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{say("ok")}})
				h.submit("hello", "auto")
				names := []string{}
				for _, tool := range h.provider.lastRequest().Tools {
					names = append(names, tool.Name)
				}
				require(t, len(names) > 10, "expected the builtin tool set, got %d", len(names))
				for i := 1; i < len(names); i++ {
					if names[i-1] > names[i] {
						failCase("tool schemas are not sorted: %v", names)
					}
				}
				return names[0] + " … " + names[len(names)-1]
			},
		},
		{
			ID: "prompt.schema-dialect", Category: "prompt", Ref: RefZCode,
			Title: "不支持的 schema 方言会剔除工具并诊断", Weight: 2,
			Run: func(t *testing.T) string {
				model := benchModel()
				model.Caps.SchemaDialect = llm.DialectConservative
				probe := tool.Func{S: tool.Spec{
					ID: "test/probe/anyof", Title: "anyOf probe",
					Schema: json.RawMessage(`{"type":"object","anyOf":[{"required":["a"]},{"required":["b"]}]}`),
				}}
				h := newAgentHarness(t, agentOptions{
					model: model, extra: []tool.Tool{probe},
					scripts: [][]llm.Chunk{say("ok")},
				})
				h.submit("hello", "auto")
				present := map[string]bool{}
				for _, schema := range h.provider.lastRequest().Tools {
					present[schema.Name] = true
				}
				require(t, !present["anyof"], "the anyOf tool must be dropped in the conservative dialect")
				require(t, present["read"], "read is expressible and must remain")
				require(t, present["glob"], "glob is expressible and must remain")
				return "unsupported schema removed, expressible tools kept"
			},
		},
		{
			ID: "prompt.deferred-tool-search", Category: "prompt", Ref: RefZCode,
			Title: "超过 40 个工具时按需检索 schema", Weight: 2,
			Run: func(t *testing.T) string {
				extras := manyExtraTools(45)
				model := benchModel()
				model.Caps.SchemaDialect = llm.DialectOpenAI
				h := newAgentHarness(t, agentOptions{
					model: model,
					extra: extras,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("tool_search", `{"query":"extra_07"}`)),
						say("done"),
					},
				})
				out := h.submit("find tool", "auto")
				requireContains(t, h.provider.request(0).System, "Tools available on request:")
				found := false
				for _, schema := range h.provider.request(0).Tools {
					if strings.HasPrefix(schema.Name, "bench__extra") {
						found = true
					}
				}
				require(t, !found, "a deferred tool schema was sent on the first request")
				requireContains(t, out.toolText(t, "tool_search"), "extra_07")
				return "45 extras deferred; tool_search returned the requested schema"
			},
		},
		{
			ID: "prompt.deferral-default-dialect", Category: "prompt", Ref: RefZCode,
			Title: "未声明方言时仍按数量延迟工具", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{
					extra: manyExtraTools(45),
					scripts: [][]llm.Chunk{
						toolStep(callChunk("tool_search", `{"query":"extra_07"}`)),
						say("done"),
					},
				})
				out := h.submit("find tool", "auto")
				requireContains(t, h.provider.request(0).System, "Tools available on request:")
				requireContains(t, out.toolText(t, "tool_search"), "extra_07")
				return "deferral is independent of the schema dialect"
			},
		},
		{
			ID: "prompt.repair", Category: "prompt", Ref: RefZCode,
			Title: "历史修复保证每个调用恰好一个结果", Weight: 3,
			Run: func(t *testing.T) string {
				callA, callB, orphan := core.NewCallID(), core.NewCallID(), core.NewCallID()
				messages := []core.Message{
					{Role: core.RoleAssistant, Parts: []core.Part{
						{Kind: core.PartToolCall, Call: &core.ToolCall{ID: callA, Name: "read"}},
						{Kind: core.PartToolCall, Call: &core.ToolCall{ID: callB, Name: "read"}},
					}},
					{Role: core.RoleTool, Parts: []core.Part{
						{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: callA, Content: []core.Part{{Kind: core.PartText, Text: "A"}}}},
						{Kind: core.PartToolResult, Result: &core.ToolResult{CallID: orphan, Content: []core.Part{{Kind: core.PartText, Text: "X"}}}},
					}},
				}
				repaired := prompt.Repair(messages)
				calls, results := map[core.CallID]int{}, map[core.CallID]int{}
				for _, m := range repaired {
					for _, p := range m.Parts {
						if p.Kind == core.PartToolCall && p.Call != nil {
							calls[p.Call.ID]++
						}
						if p.Kind == core.PartToolResult && p.Result != nil {
							results[p.Result.CallID]++
						}
					}
				}
				requireEq(t, calls[callA], 1)
				requireEq(t, results[callA], 1)
				requireEq(t, calls[callB], 1)
				requireEq(t, results[callB], 1)
				requireEq(t, results[orphan], 0)
				return "missing result synthesized, orphan result dropped"
			},
		},
	}
}

// manyExtraTools builds enough plugin tools to push the resolved set past the
// 40-tool deferral threshold.
func manyExtraTools(n int) []tool.Tool {
	out := make([]tool.Tool, 0, n)
	for i := 0; i < n; i++ {
		id := tool.ID(fmt.Sprintf("plugin/bench/extra_%02d", i))
		out = append(out, tool.Func{
			S: tool.Spec{
				ID: id, Title: "extra", Description: "benchmark extra tool " + string(id),
				Schema: json.RawMessage(`{"type":"object","properties":{}}`),
			},
			RunFn: func(context.Context, tool.Env, tool.Call, tool.Plan) (tool.Result, error) {
				return tool.TextResult("extra ran"), nil
			},
		})
	}
	return out
}
