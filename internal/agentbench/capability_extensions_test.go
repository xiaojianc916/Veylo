package agentbench

import (
	"context"
	"encoding/json"
	"testing"

	"veylo/internal/agent/core"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/tool"
)

func subagentCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "subagents.foreground", Category: "subagents", Ref: RefBoth,
			Title: "前台子代理返回报告且参数完整", Weight: 3,
			Run: func(t *testing.T) string {
				spawner := &fakeSpawner{report: "CHILD-REPORT: found three call sites"}
				h := newAgentHarness(t, agentOptions{
					spawner: spawner,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("task", `{"agent":"explore","prompt":"look for callers","mode":"plan","maxSteps":3}`)),
						say("done"),
					},
				})
				out := h.submit("delegate", "auto")
				requireEq(t, out.status(), "completed")
				requireContains(t, out.toolText(t, "task"), "CHILD-REPORT")
				spec := spawner.lastSpec()
				requireEq(t, spec.Agent, "explore")
				requireEq(t, spec.Prompt, "look for callers")
				requireEq(t, spec.Mode, "plan")
				requireEq(t, spec.MaxSteps, 3)
				requireEq(t, spec.Workspace, h.root)
				requireEq(t, string(spec.Parent), string(h.id))
				require(t, !spec.Background, "foreground spawn marked background")
				require(t, spawner.waited, "foreground task did not wait for the report")
				return "spec forwarded (agent/prompt/mode/steps/workspace/parent), report returned inline"
			},
		},
		{
			ID: "subagents.background", Category: "subagents", Ref: RefBoth,
			Title: "后台子代理立即返回", Weight: 2,
			Run: func(t *testing.T) string {
				spawner := &fakeSpawner{report: "late report"}
				h := newAgentHarness(t, agentOptions{
					spawner: spawner,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("task", `{"agent":"explore","prompt":"scan","background":true}`)),
						say("done"),
					},
				})
				out := h.submit("delegate", "auto")
				requireContains(t, out.toolText(t, "task"), "background")
				require(t, spawner.lastSpec().Background, "background flag was not forwarded")
				require(t, !spawner.waited, "a background task blocked on the child")
				return "background spawn returned immediately with a task notice"
			},
		},
		{
			ID: "subagents.unavailable", Category: "subagents", Ref: RefCore,
			Title: "无 spawner 时任务 tool 失败关闭", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("task", `{"agent":"explore","prompt":"x"}`)),
					say("done"),
				}})
				out := h.submit("delegate", "auto")
				requireContains(t, out.toolText(t, "task"), "Subagents are not available")
				return "task tool reports unavailability instead of faking a child"
			},
		},
		{
			ID: "subagents.spawn-error", Category: "subagents", Ref: RefBoth,
			Title: "spawn 失败作为工具错误返回", Weight: 2,
			Run: func(t *testing.T) string {
				spawner := &fakeSpawner{err: jsonError{"child quota exhausted"}}
				h := newAgentHarness(t, agentOptions{
					spawner: spawner,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("task", `{"agent":"explore","prompt":"x"}`)),
						say("done"),
					},
				})
				out := h.submit("delegate", "auto")
				text := out.toolText(t, "task")
				requireContains(t, text, "Cannot start subagent")
				requireContains(t, text, "child quota exhausted")
				return "spawn error surfaced to the model without failing the turn"
			},
		},
	}
}

// jsonError is a tiny error type for spawn failures.
type jsonError struct{ message string }

func (e jsonError) Error() string { return e.message }

func extensionCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "extensions.skill", Category: "extensions", Ref: RefZCode,
			Title: "Skill 目录与按需加载", Weight: 2,
			Run: func(t *testing.T) string {
				skills := &fakeSkills{bodies: map[string]string{
					"deploy": "Run the deployment checklist.",
				}}
				h := newAgentHarness(t, agentOptions{
					skills: skills, loader: skills,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("skill", `{"name":"deploy","arguments":"production"}`)),
						say("done"),
					},
				})
				out := h.submit("deploy", "auto")
				requireContains(t, h.provider.request(0).System, "# Available skills")
				requireContains(t, h.provider.request(0).System, "deploy")
				text := out.toolText(t, "skill")
				requireContains(t, text, "Run the deployment checklist.")
				requireContains(t, text, "Arguments: production")
				return "catalog in the system prompt; body and arguments loaded by the tool"
			},
		},
		{
			ID: "extensions.skill-suggestion", Category: "extensions", Ref: RefZCode,
			Title: "未知技能给出相近名称", Weight: 1,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{env: func(f *fixture) tool.Env {
					return tool.Env{
						WorkspaceRoot: f.root, MemoryDir: f.memory, ReadStates: f.state,
						Tools: f.set, Blobs: f.blobs, Tasks: f.tasks, Interact: f.interact,
						Skills: &fakeSkills{bodies: map[string]string{"deploy": "body"}},
					}
				}})
				res := f.call("builtin/prompt/skill", map[string]any{"name": "deploi"})
				require(t, res.IsError, "unknown skill should error")
				requireContains(t, resultText(res), "Did you mean deploy?")
				return "levenshtein suggestion repaired the typo"
			},
		},
		{
			ID: "extensions.memory-scopes", Category: "extensions", Ref: RefZCode,
			Title: "记忆的作用域、搜索与删除", Weight: 2,
			Run: func(t *testing.T) string {
				f := newFixture(t, fixtureOptions{})
				user := f.call("builtin/memory/memory", map[string]any{
					"action": "write", "scope": "user", "name": "build-notes", "content": "user build uses bun",
				})
				require(t, !user.IsError, "user memory write: %s", resultText(user))
				project := f.call("builtin/memory/memory", map[string]any{
					"action": "write", "scope": "project", "name": "build-notes", "content": "project build uses make",
				})
				require(t, !project.IsError, "project memory write: %s", resultText(project))
				list := f.call("builtin/memory/memory", map[string]any{"action": "list", "scope": "user"})
				requireContains(t, resultText(list), "build-notes")
				search := f.call("builtin/memory/memory", map[string]any{
					"action": "search", "scope": "project", "query": "make",
				})
				requireContains(t, resultText(search), "project build uses make")
				requireNotContains(t, resultText(search), "user build uses bun")
				del := f.call("builtin/memory/memory", map[string]any{
					"action": "delete", "scope": "user", "name": "build-notes",
				})
				requireContains(t, resultText(del), "Deleted")
				gone := f.call("builtin/memory/memory", map[string]any{
					"action": "read", "scope": "user", "name": "build-notes",
				})
				require(t, gone.IsError, "deleted memory still readable")
				return "user/project scopes isolated; search and delete work; index rebuilt"
			},
		},
		{
			ID: "extensions.todo", Category: "extensions", Ref: RefBoth,
			Title: "Todo 写入、投影与读取", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("todo", `{"todos":[{"content":"inspect","status":"completed"},{"content":"edit","status":"in_progress"},{"content":"test","status":"pending"}]}`)),
					toolStep(callChunk("todo_read", `{}`)),
					say("done"),
				}})
				out := h.submit("plan work", "auto")
				requireEq(t, len(out.proj.Todos), 3)
				requireEq(t, out.proj.Todos[1].Content, "edit")
				requireEq(t, string(out.proj.Todos[1].Status), "in_progress")
				read := out.toolText(t, "todo_read")
				requireContains(t, read, "[x] inspect")
				requireContains(t, read, "[~] edit")
				requireContains(t, read, "[ ] test")
				return "list stored in the projection and read back by TodoRead"
			},
		},
		{
			ID: "extensions.ask-user", Category: "extensions", Ref: RefBoth,
			Title: "ask_user 的持久化交互", Weight: 2,
			Run: func(t *testing.T) string {
				interact := &scriptInteractor{handler: answerQuestion("blue")}
				h := newAgentHarness(t, agentOptions{
					interact: interact,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("ask_user", `{"question":"Which color?","options":["blue","green"]}`)),
						say("done"),
					},
				})
				out := h.submit("ask", "auto")
				requireContains(t, out.toolText(t, "ask_user"), "The user answered: blue")
				requireEq(t, interact.count(core.InteractionQuestion), 1)
				requireEq(t, len(out.ofType(core.TypeInteractionRequested)), 1)
				requireEq(t, len(out.ofType(core.TypeInteractionResolved)), 1)
				return "question requested, answered, and both events persisted"
			},
		},
		{
			ID: "extensions.submit-plan", Category: "extensions", Ref: RefZCode,
			Title: "submit_plan 审批", Weight: 2,
			Run: func(t *testing.T) string {
				interact := &scriptInteractor{handler: reviewPlan(true, "")}
				h := newAgentHarness(t, agentOptions{
					interact: interact,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("submit_plan", `{"plan":"1. read\n2. edit"}`)),
						say("done"),
					},
				})
				out := h.submit("plan", "auto")
				requireContains(t, out.toolText(t, "submit_plan"), "approved the plan")
				requireEq(t, interact.count(core.InteractionPlanReview), 1)
				return "plan review request delivered and approval returned to the model"
			},
		},
		{
			ID: "extensions.custom-tool", Category: "extensions", Ref: RefZCode,
			Title: "MCP 形状的注册工具可调用", Weight: 2,
			Run: func(t *testing.T) string {
				echo := tool.Func{
					S: tool.Spec{
						ID: "mcp/bench/echo", Title: "Echo", MaxEffects: tool.EffectRead,
						Description: "echo the query",
						Schema:      json.RawMessage(`{"type":"object","required":["query"],"properties":{"query":{"type":"string"}}}`),
						MaxOutput:   1024,
					},
					PlanFn: func(context.Context, tool.Env, json.RawMessage) (tool.Plan, error) {
						return tool.Plan{Effects: tool.EffectRead}, nil
					},
					RunFn: func(_ context.Context, _ tool.Env, call tool.Call, _ tool.Plan) (tool.Result, error) {
						var args struct {
							Query string `json:"query"`
						}
						_ = json.Unmarshal(call.Args, &args)
						return tool.TextResult("echo: " + args.Query), nil
					},
				}
				h := newAgentHarness(t, agentOptions{
					extra: []tool.Tool{echo},
					scripts: [][]llm.Chunk{
						toolStep(callChunk("mcp__bench__echo", `{"query":"hi"}`)),
						say("done"),
					},
				})
				out := h.submit("use mcp", "auto")
				requireContains(t, out.toolText(t, "mcp__bench__echo"), "echo: hi")
				return "a source-qualified plugin/MCP tool joined the turn's frozen set"
			},
		},
	}
}
