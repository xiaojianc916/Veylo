package agentbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"veylo/internal/agent/change"
	"veylo/internal/agent/core"
	"veylo/internal/agent/exec"
	"veylo/internal/agent/hook"
	"veylo/internal/agent/llm"
	"veylo/internal/agent/policy"
	"veylo/internal/agent/session"
	"veylo/internal/agent/store"
	"veylo/internal/agent/tool"
)

// planFor builds the minimal plan a policy decision needs.
func planFor(effects tool.Effects, targets ...tool.Target) tool.Plan {
	return tool.Plan{Effects: effects, Targets: targets}
}

func decide(mode policy.Mode, name string, plan tool.Plan, bounds policy.Boundaries, rules ...policy.Rule) policy.Verdict {
	return policy.Decide(policy.Input{Mode: mode, ToolName: name, Plan: plan, Rules: rules, Bounds: bounds})
}

func permissionCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "permissions.mode-matrix", Category: "permissions", Ref: RefBoth,
			Title: "四种模式的权限矩阵", Weight: 3,
			Run: func(t *testing.T) string {
				root := t.TempDir()
				bounds := policy.Boundaries{WorkspaceRoot: root}
				read := planFor(tool.EffectRead, tool.Target{Kind: tool.TargetPath, Value: "a.txt"})
				write := planFor(tool.EffectWrite, tool.Target{Kind: tool.TargetPath, Value: "a.txt"})
				exec := planFor(tool.EffectExec, tool.Target{Kind: tool.TargetCommand, Value: "npm test", Argv: []string{"npm", "test"}})
				destructive := planFor(tool.EffectDestructive)
				readOnlyExec := planFor(tool.EffectExec, tool.Target{
					Kind: tool.TargetCommand, Value: "git status", Argv: []string{"git", "status"}, ReadOnly: true,
				})
				matrix := []struct {
					mode policy.Mode
					plan tool.Plan
					want policy.Decision
				}{
					{policy.ModePlan, read, policy.Allow},
					{policy.ModeAsk, read, policy.Allow},
					{policy.ModeAutoEdit, read, policy.Allow},
					{policy.ModeAuto, read, policy.Allow},
					{policy.ModePlan, write, policy.Deny},
					{policy.ModeAsk, write, policy.Ask},
					{policy.ModeAutoEdit, write, policy.Allow},
					{policy.ModeAuto, write, policy.Allow},
					{policy.ModePlan, exec, policy.Deny},
					{policy.ModeAsk, exec, policy.Ask},
					{policy.ModeAutoEdit, exec, policy.Ask},
					{policy.ModeAuto, exec, policy.Allow},
					{policy.ModePlan, destructive, policy.Deny},
					{policy.ModeAsk, destructive, policy.Ask},
					{policy.ModeAutoEdit, destructive, policy.Ask},
					{policy.ModeAuto, destructive, policy.Ask},
					{policy.ModePlan, readOnlyExec, policy.Allow},
				}
				for _, row := range matrix {
					got := decide(row.mode, "tool", row.plan, bounds).Decision
					if got != row.want {
						failCase("%s with effects %s: got %s, want %s", row.mode, row.plan.Effects, got, row.want)
					}
				}
				return "17 mode×effect cells match the declared matrix"
			},
		},
		{
			ID: "permissions.rules-precedence", Category: "permissions", Ref: RefBoth,
			Title: "规则的 allow/deny 优先级与动态目标", Weight: 3,
			Run: func(t *testing.T) string {
				root := t.TempDir()
				bounds := policy.Boundaries{WorkspaceRoot: root}
				rules := []policy.Rule{
					{ID: "allow-md", Text: "write(*.md)", Action: policy.ActionAllow},
					{ID: "deny-secret", Text: "write(secret.md)", Action: policy.ActionDeny},
				}
				notes := planFor(tool.EffectWrite, tool.Target{Kind: tool.TargetPath, Value: "notes.md"})
				secret := planFor(tool.EffectWrite, tool.Target{Kind: tool.TargetPath, Value: "secret.md"})
				if got := decide(policy.ModeAsk, "write", notes, bounds); got.Decision != policy.Ask {
					failCase("baseline ask mode: %+v", got)
				}
				if got := decide(policy.ModeAsk, "write", notes, bounds, rules...); got.Decision != policy.Allow {
					failCase("allow rule did not relax ask: %+v", got)
				}
				if got := decide(policy.ModeAsk, "write", secret, bounds, rules...); got.Decision != policy.Deny {
					failCase("deny rule must win: got %+v", got)
				}
				toolWide := []policy.Rule{{ID: "ask-edit", Text: "edit", Action: policy.ActionAsk}}
				editPlan := planFor(tool.EffectWrite, tool.Target{Kind: tool.TargetPath, Value: "x.go"})
				if got := decide(policy.ModeAuto, "edit", editPlan, bounds, toolWide...); got.Decision != policy.Ask {
					failCase("tool-wide ask rule in auto mode: got %+v", got)
				}
				dynamic := planFor(tool.EffectWrite, tool.Target{Kind: tool.TargetPath, Value: "anything.md", Dynamic: true})
				if got := decide(policy.ModeAsk, "write", dynamic, bounds, rules...); got.Decision != policy.Ask || got.Source != "boundary" {
					failCase("a rule must never allow a dynamic target: got %+v", got)
				}
				return "specific deny beats allow; tool-wide rules apply; dynamic target forced to ask"
			},
		},
		{
			ID: "permissions.boundaries", Category: "permissions", Ref: RefZCode,
			Title: "工作区边界、授权根与保护路径", Weight: 3,
			Run: func(t *testing.T) string {
				root := t.TempDir()
				authorized := t.TempDir()
				bounds := policy.Boundaries{
					WorkspaceRoot: root,
					Authorized:    []string{authorized},
					Protected:     []string{filepath.Join(root, ".git")},
				}
				outside := planFor(tool.EffectWrite, tool.Target{Kind: tool.TargetPath, Value: filepath.Join(t.TempDir(), "x.txt")})
				if got := decide(policy.ModeAuto, "write", outside, bounds); got.Decision != policy.Ask || got.Source != "boundary" {
					failCase("outside path in auto mode: got %+v", got)
				}
				allowed := planFor(tool.EffectWrite, tool.Target{Kind: tool.TargetPath, Value: filepath.Join(authorized, "x.txt")})
				if got := decide(policy.ModeAuto, "write", allowed, bounds); got.Decision != policy.Allow {
					failCase("authorized root should allow: got %+v", got)
				}
				protected := planFor(tool.EffectWrite, tool.Target{Kind: tool.TargetPath, Value: filepath.Join(root, ".git", "config")})
				if got := decide(policy.ModeAuto, "write", protected, bounds); got.Decision != policy.Ask || got.Source != "boundary" {
					failCase("protected path: got %+v", got)
				}
				readProtected := planFor(tool.EffectRead, tool.Target{Kind: tool.TargetPath, Value: filepath.Join(root, ".git", "config")})
				if got := decide(policy.ModeAuto, "read", readProtected, bounds); got.Decision != policy.Allow {
					failCase("reading a protected path should stay allowed: got %+v", got)
				}
				return "outside asks, authorized root allows, protected writes ask, protected reads allow"
			},
		},
		{
			ID: "permissions.approval-batch", Category: "permissions", Ref: RefBoth,
			Title: "批量审批卡与两次写入", Weight: 3,
			Run: func(t *testing.T) string {
				interact := &scriptInteractor{handler: approveCalls(false)}
				h := newAgentHarness(t, agentOptions{
					interact: interact,
					scripts: [][]llm.Chunk{
						{
							llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "write", Args: `{"file_path":"a.txt","content":"A"}`}},
							llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 1, Name: "write", Args: `{"file_path":"b.txt","content":"B"}`}},
							doneChunk("tool_use"),
						},
						say("done"),
					},
				})
				out := h.submit("write both", "ask")
				requireEq(t, out.status(), "completed")
				requireEq(t, interact.count(core.InteractionApproval), 1)
				requireEq(t, mustReadWorkspaceFile(t, h.root, "a.txt"), "A")
				requireEq(t, mustReadWorkspaceFile(t, h.root, "b.txt"), "B")
				items := 0
				for _, req := range interact.requests {
					if req.Kind != core.InteractionApproval {
						continue
					}
					var payload core.ApprovalRequest
					_ = json.Unmarshal(req.Payload, &payload)
					items = len(payload.Items)
				}
				requireEq(t, items, 2)
				requireEq(t, len(out.ofType(core.TypeInteractionRequested)), 1)
				requireEq(t, len(out.ofType(core.TypeInteractionResolved)), 1)
				return "one scoped interaction carried both calls; both files written after approval"
			},
		},
		{
			ID: "permissions.pre-approval-rule", Category: "permissions", Ref: RefOI,
			Title: "预先写入的允许规则绕过审批", Weight: 2,
			Run: func(t *testing.T) string {
				interact := &scriptInteractor{}
				h := newAgentHarness(t, agentOptions{
					interact: interact,
					seedRules: []policy.Rule{{
						ID: "allow-approved", Text: "write(approved.txt)", Action: policy.ActionAllow,
					}},
					scripts: [][]llm.Chunk{
						toolStep(callChunk("write", `{"file_path":"approved.txt","content":"ok"}`)),
						say("done"),
					},
				})
				out := h.submit("write", "ask")
				requireEq(t, out.status(), "completed")
				requireEq(t, interact.count(core.InteractionApproval), 0)
				requireEq(t, mustReadWorkspaceFile(t, h.root, "approved.txt"), "ok")
				return "a stored allow rule ran the write in ask mode with no approval card"
			},
		},
		{
			ID: "permissions.remember-rule", Category: "permissions", Ref: RefZCode,
			Title: "审批“总是允许”持久化规则", Weight: 3,
			Run: func(t *testing.T) string {
				interact := &scriptInteractor{handler: approveCalls(true)}
				h := newAgentHarness(t, agentOptions{
					interact: interact,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("write", `{"file_path":"a.txt","content":"one"}`)),
						say("first"),
						toolStep(callChunk("write", `{"file_path":"a.txt","content":"two"}`)),
						say("second"),
					},
				})
				first := h.submit("write once", "ask")
				requireEq(t, first.status(), "completed")
				requireEq(t, h.rules.count(), 1)
				second := h.submit("write again", "ask")
				requireEq(t, second.status(), "completed")
				requireEq(t, mustReadWorkspaceFile(t, h.root, "a.txt"), "two")
				requireEq(t, interact.count(core.InteractionApproval), 1)
				return "remember created one session rule; the second write needed no approval"
			},
		},
		{
			ID: "permissions.plan-mode", Category: "permissions", Ref: RefBoth,
			Title: "Plan 模式隐藏写工具并拒绝写入", Weight: 3,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{
					scripts: [][]llm.Chunk{
						toolStep(callChunk("write", `{"file_path":"blocked.txt","content":"no"}`)),
						say("done"),
					},
				})
				out := h.submit("try to write", "plan")
				requireEq(t, out.status(), "completed")
				for _, schema := range h.provider.request(0).Tools {
					if schema.Name == "write" || schema.Name == "edit" {
						failCase("plan mode exposed write tool %q", schema.Name)
					}
				}
				requireContains(t, out.toolText(t, "write"), "not available")
				if _, err := readWorkspaceFile(t, h.root, "blocked.txt"); err == nil {
					failCase("plan mode wrote a file")
				}
				return "write schema hidden; the call failed closed and wrote nothing"
			},
		},
		{
			ID: "permissions.plan-control-tools", Category: "permissions", Ref: RefZCode,
			Title: "Plan 模式仍允许控制类工具", Weight: 3,
			Run: func(t *testing.T) string {
				interact := &scriptInteractor{handler: func(in core.Interaction) core.Response {
					switch in.Kind {
					case core.InteractionQuestion:
						raw, _ := json.Marshal(core.QuestionResponse{Answer: "ok"})
						return core.Response{Answered: true, Data: raw}
					case core.InteractionPlanReview:
						raw, _ := json.Marshal(core.PlanReviewResponse{Approved: true})
						return core.Response{Answered: true, Data: raw}
					}
					return core.Response{Answered: true, Data: json.RawMessage(`{"decisions":[]}`)}
				}}
				h := newAgentHarness(t, agentOptions{
					interact: interact,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("submit_plan", `{"plan":"1. read"}`)),
						toolStep(callChunk("ask_user", `{"question":"proceed?","options":["yes"]}`)),
						toolStep(callChunk("todo", `{"todos":[{"content":"explore","status":"in_progress"}]}`)),
						toolStep(callChunk("exit_plan_mode", `{"plan":"1. read","mode":"auto"}`)),
						say("done"),
					},
				})
				out := h.submit("plan", "plan")
				requireEq(t, out.status(), "completed")
				for _, f := range out.toolFinished(t) {
					if f.Status != "ok" {
						failCase("%s is %s in plan mode: %s", f.Name, f.Status, out.toolText(t, f.Name))
					}
				}
				requireEq(t, h.actor.Snapshot().Mode, "auto")
				return "submit_plan, ask_user, todo and exit_plan_mode all ran in plan mode"
			},
		},
		{
			ID: "permissions.denial-explained", Category: "permissions", Ref: RefBoth,
			Title: "拒绝原因进入模型上下文", Weight: 2,
			Run: func(t *testing.T) string {
				outside := filepath.Join(t.TempDir(), "outside.txt")
				interact := &scriptInteractor{handler: denyCalls()}
				h := newAgentHarness(t, agentOptions{
					interact: interact,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("write", `{"file_path":"`+slash(outside)+`","content":"no"}`)),
						say("done"),
					},
				})
				out := h.submit("write outside", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, interact.count(core.InteractionApproval), 1)
				modelText := deniedResultText(h.provider.request(1))
				require(t, strings.Contains(modelText, "Denied") || strings.Contains(modelText, "denied"),
					"the model was not told the user denied the write; it only saw: %q", modelText)
				return "the user's denial reason reached the next model request"
			},
		},
		{
			ID: "permissions.enter-exit-plan", Category: "permissions", Ref: RefBoth,
			Title: "回合内进入/退出 plan 模式", Weight: 3,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("enter_plan_mode", `{"reason":"design"}`)),
					toolStep(callChunk("write", `{"file_path":"blocked.txt","content":"no"}`)),
					toolStep(callChunk("exit_plan_mode", `{"plan":"write the file","mode":"autoedit"}`)),
					toolStep(callChunk("write", `{"file_path":"allowed.txt","content":"yes"}`)),
					say("done"),
				}})
				out := h.submit("plan then write", "auto")
				requireEq(t, out.status(), "completed")
				if _, err := readWorkspaceFile(t, h.root, "allowed.txt"); err != nil {
					var names strings.Builder
					for _, f := range out.toolFinished(t) {
						fmt.Fprintf(&names, "%s=%s(%s); ", f.Name, f.Status, out.toolText(t, f.Name))
					}
					failCase("write after exit_plan_mode did not run; requests=%d mode=%q finished: %s",
						h.provider.requestCount(), h.actor.Snapshot().Mode, names.String())
				}
				if _, err := readWorkspaceFile(t, h.root, "blocked.txt"); err == nil {
					failCase("a write slipped through while plan mode was active")
				}
				requireEq(t, h.actor.Snapshot().Mode, "autoedit")
				return "plan write denied, exit switched to autoedit, second write succeeded"
			},
		},
		{
			ID: "permissions.outside-fail-closed", Category: "permissions", Ref: RefZCode,
			Title: "无人审批时边界写入失败关闭", Weight: 3,
			Run: func(t *testing.T) string {
				outside := filepath.Join(t.TempDir(), "outside.txt")
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("write", `{"file_path":"`+slash(outside)+`","content":"no"}`)),
					say("done"),
				}})
				out := h.submit("escape", "auto")
				finished := out.toolFinished(t)
				requireEq(t, len(finished), 1)
				require(t, finished[0].Status == "denied" || finished[0].Status == "error",
					"outside write status %q, result %+v", finished[0].Status, finished[0].Result)
				if _, err := os.Stat(outside); err == nil {
					failCase("outside file was written without approval")
				}
				return "boundary write denied when no interactor can approve"
			},
		},
		{
			ID: "permissions.protected-approved", Category: "permissions", Ref: RefZCode,
			Title: "保护路径写入需要审批", Weight: 2,
			Run: func(t *testing.T) string {
				interact := &scriptInteractor{handler: approveCalls(false)}
				h := newAgentHarness(t, agentOptions{
					interact: interact,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("write", `{"file_path":".git/config","content":"[core]"}`)),
						say("done"),
					},
				})
				out := h.submit("write git config", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, interact.count(core.InteractionApproval), 1)
				requireContains(t, mustReadWorkspaceFile(t, h.root, ".git/config"), "[core]")
				return "protected .git write produced exactly one approval card"
			},
		},
		{
			ID: "permissions.unknown-tool", Category: "permissions", Ref: RefCore,
			Title: "未知工具失败关闭", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("not_a_tool", `{}`)),
					say("done"),
				}})
				out := h.submit("call unknown", "auto")
				requireEq(t, out.status(), "completed")
				finished := out.toolFinished(t)
				requireEq(t, len(finished), 1)
				requireContains(t, out.toolText(t, "not_a_tool"), "not available")
				assertTurnProtocol(t, out.events)
				return "unknown tool answered with a model-visible error, turn intact"
			},
		},
		{
			ID: "permissions.invalid-schema", Category: "permissions", Ref: RefZCode,
			Title: "schema 校验拒绝缺参数调用", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("write", `{"file_path":"x.txt"}`)),
					say("done"),
				}})
				out := h.submit("bad call", "auto")
				requireEq(t, len(out.toolFinished(t)), 1)
				requireContains(t, out.toolText(t, "write"), "Invalid arguments")
				if _, err := readWorkspaceFile(t, h.root, "x.txt"); err == nil {
					failCase("invalid args still wrote a file")
				}
				return "missing content rejected before Plan, no side effect"
			},
		},
	}
}

// slash makes a Windows path safe inside JSON without changing its meaning.
func slash(path string) string {
	return strings.ReplaceAll(path, `\`, `\\`)
}

func sessionCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "session.protocol-invariants", Category: "session", Ref: RefCore,
			Title: "事件序列与调用/结果配对", Weight: 3,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					{
						llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 0, Name: "glob", Args: `{"pattern":"*.go"}`}},
						llm.Chunk{Kind: llm.StreamCall, Call: &llm.CallDelta{Index: 1, Name: "read", Args: `{"file_path":"a.txt"}`}},
						doneChunk("tool_use"),
					},
					toolStep(callChunk("write", `{"file_path":"b.txt","content":"x"}`)),
					say("done"),
				}})
				out := h.submit("work", "auto")
				requireEq(t, out.status(), "completed")
				assertTurnProtocol(t, out.events)
				requireEq(t, len(out.toolFinished(t)), 3)
				return "sequence monotonic; 3 calls each with exactly one result; 1 turn start/end"
			},
		},
		{
			ID: "session.projection-pure", Category: "session", Ref: RefZCode,
			Title: "fork 重放得到相同投影", Weight: 3,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("write", `{"file_path":"a.txt","content":"x"}`)),
					say("done"),
				}})
				out := h.submit("work", "auto")
				head, _ := h.log.Head(context.Background(), h.id)
				fork, err := h.actor.Fork(context.Background(), head)
				if err != nil {
					failCase("fork: %v", err)
				}
				defer fork.Close()
				if string(fork.ID()) == string(h.id) {
					failCase("fork kept the parent session id")
				}
				requireEq(t, len(fork.Snapshot().Messages), len(out.proj.Messages))
				requireEq(t, fork.Snapshot().TurnStatus, out.proj.TurnStatus)
				events, _ := h.log.Read(context.Background(), fork.ID(), 0, 0)
				requireEq(t, countType(events, core.TypeSessionForked), 1)
				return "fork copied all events and produced the same projection"
			},
		},
		{
			ID: "session.snapshot-resume", Category: "session", Ref: RefZCode,
			Title: "关闭再打开恢复投影", Weight: 3,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("write", `{"file_path":"a.txt","content":"x"}`)),
					say("done"),
				}})
				before := h.submit("work", "auto")
				draft := h.actor.Snapshot()
				h.reopen()
				after := h.actor.Snapshot()
				requireEq(t, len(after.Messages), len(before.proj.Messages))
				requireEq(t, after.Usage.InputTokens+after.Usage.OutputTokens,
					before.proj.Usage.InputTokens+before.proj.Usage.OutputTokens)
				requireEq(t, after.TurnStatus, draft.TurnStatus)
				snap, err := h.log.Load(context.Background(), h.id, session.ProjectionVersion)
				if err != nil {
					failCase("snapshot was not saved: %v", err)
				}
				require(t, snap.Seq > 0, "snapshot seq is zero")
				return "snapshot persisted at the idle boundary; reopen restored the projection"
			},
		},
		{
			ID: "session.model-switch", Category: "session", Ref: RefOI,
			Title: "会话中切换模型在下一回合生效", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					say("first"), say("second"),
				}})
				h.submit("hello", "auto")
				if err := h.actor.SetModel(context.Background(), "other-model"); err != nil {
					failCase("SetModel: %v", err)
				}
				out := h.submit("again", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, h.provider.lastRequest().Model, "other-model")
				requireEq(t, h.actor.Snapshot().Model, "other-model")
				return "model set mid-session was used by the next turn's request and recorded"
			},
		},
		{
			ID: "session.mode-persist", Category: "session", Ref: RefCore,
			Title: "会话模式在未显式传参时生效", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("write", `{"file_path":"mode.txt","content":"auto"}`)),
					say("done"),
				}})
				if err := h.actor.SetMode(context.Background(), "auto"); err != nil {
					failCase("SetMode: %v", err)
				}
				before, err := h.log.Head(context.Background(), h.id)
				if err != nil {
					failCase("%v", err)
				}
				sub := h.actor.Subscribe(session.SubOptions{From: before, Internal: true})
				defer sub.Close()
				if err := h.actor.Submit(context.Background(), session.TurnInput{
					Text: "write with the stored mode", Workspace: h.root,
				}); err != nil {
					failCase("submit: %v", err)
				}
				waitTurnSubscription(t, sub, h.log, h.id, before, h.timeout)
				requireEq(t, mustReadWorkspaceFile(t, h.root, "mode.txt"), "auto")
				requireEq(t, h.actor.Snapshot().Mode, "auto")
				return "TurnInput without Mode inherited the session's stored auto mode"
			},
		},
		{
			ID: "session.read-hydration", Category: "session", Ref: RefZCode,
			Title: "恢复后无需重读即可编辑", Weight: 3,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					toolStep(callChunk("read", `{"file_path":"code.go"}`)),
					say("read it"),
					toolStep(callChunk("edit", `{"file_path":"code.go","old_string":"old","new_string":"new"}`)),
					say("edited"),
				}})
				writeWorkspaceFile(t, h.root, "code.go", "old\n")
				h.submit("read", "auto")
				h.reopen()
				out := h.submit("edit without reading", "auto")
				requireEq(t, out.status(), "completed")
				if got := mustReadWorkspaceFile(t, h.root, "code.go"); got != "new\n" {
					failCase("edit after reopen did not apply (file=%q); edit result: %s", got, out.toolText(t, "edit"))
				}
				return "read state rebuilt from the persisted read display after reopen"
			},
		},
		{
			ID: "session.crash-recovery", Category: "session", Ref: RefZCode,
			Title: "崩溃恢复补齐中断结果", Weight: 3,
			Run: func(t *testing.T) string {
				var startedCall, untouchedCall core.CallID
				h := newAgentHarness(t, agentOptions{
					seed: func(_ string, log *store.Memory, id core.SessionID) {
						startedCall, untouchedCall = seedOpenTurn(t, log, id)
					},
					scripts: [][]llm.Chunk{say("resumed")},
				})
				events, err := h.log.Read(context.Background(), h.id, 0, 0)
				if err != nil {
					failCase("%v", err)
				}
				finished := map[core.CallID]core.ToolFinishedData{}
				for _, e := range events {
					if e.Type != core.TypeToolFinished {
						continue
					}
					var data core.ToolFinishedData
					if err := json.Unmarshal(e.Payload, &data); err != nil {
						failCase("%v", err)
					}
					finished[data.Call] = data
				}
				require(t, finished[startedCall].Status == "interrupted", "started call: %+v", finished[startedCall])
				requireEq(t, string(finished[startedCall].Executed), "unknown")
				requireEq(t, string(finished[untouchedCall].Executed), "false")
				requireEq(t, countType(events, core.TypeTurnEnded), 1)
				requireEq(t, countType(events, core.TypeRecoveryApplied), 1)
				requireEq(t, countType(events, core.TypeToolStarted), 1)
				requireEq(t, h.actor.Snapshot().TurnStatus, "interrupted")
				return "2 calls repaired (1 maybe-executed, 1 never ran), 1 turn ended, no re-execution"
			},
		},
		{
			ID: "session.fork-independent", Category: "session", Ref: RefBoth,
			Title: "fork 后两个会话互不影响", Weight: 2,
			Run: func(t *testing.T) string {
				h := newAgentHarness(t, agentOptions{scripts: [][]llm.Chunk{
					say("first"),
					say("only in fork"),
				}})
				h.submit("hello", "auto")
				head, _ := h.log.Head(context.Background(), h.id)
				fork, err := h.actor.Fork(context.Background(), head)
				if err != nil {
					failCase("%v", err)
				}
				defer fork.Close()
				parentCount := len(h.actor.Snapshot().Messages)
				if err := fork.Submit(context.Background(), session.TurnInput{Text: "branch", Mode: "auto", Workspace: h.root}); err != nil {
					failCase("%v", err)
				}
				sub := fork.Subscribe(session.SubOptions{From: head, Internal: true})
				waitTurnSubscription(t, sub, h.log, fork.ID(), head, 10*time.Second)
				sub.Close()
				require(t, len(fork.Snapshot().Messages) > parentCount, "fork did not grow")
				requireEq(t, len(h.actor.Snapshot().Messages), parentCount)
				return "fork's new turn did not touch the parent projection"
			},
		},
		{
			ID: "session.rewind-files", Category: "session", Ref: RefBoth,
			Title: "Rewind 恢复文件改动", Weight: 3,
			Run: func(t *testing.T) string {
				mem := store.NewMemory()
				h := newAgentHarness(t, agentOptions{
					scripts: [][]llm.Chunk{
						toolStep(callChunk("write", `{"file_path":"made.txt","content":"created"}`)),
						say("done"),
					},
					tracker: func(root string) exec.Tracker {
						return change.New(change.Deps{Options: change.Options{
							Blobs: mem.Blobs(), WorkspaceRoot: root,
							ShadowDir: filepath.Join(t.TempDir(), "shadow"),
						}})
					},
				})
				out := h.submit("write", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, mustReadWorkspaceFile(t, h.root, "made.txt"), "created")
				turn := out.ofType(core.TypeTurnStarted)[0].Turn
				if _, err := h.actor.Rewind(context.Background(), turn, nil); err != nil {
					failCase("rewind: %v", err)
				}
				if _, err := os.Stat(filepath.Join(h.root, "made.txt")); !errors.Is(err, os.ErrNotExist) {
					failCase("file still exists after rewind: %v", err)
				}
				events, _ := h.log.Read(context.Background(), h.id, 0, 0)
				requireEq(t, countType(events, core.TypeChangeRestored), 1)
				return "exact pre-image restored the file to absent and recorded change.restored"
			},
		},
	}
}

func hookCases() []capabilityCase {
	return []capabilityCase{
		{
			ID: "hooks.prompt-deny", Category: "hooks", Ref: RefZCode,
			Title: "UserPromptSubmit 拒绝提示词", Weight: 2,
			Run: func(t *testing.T) string {
				hooks := hook.NewSet(hook.Options{})
				_ = hooks.Add(hook.Func{
					HookID: "deny-prompt", HookSource: hook.SourceUser,
					HookEvents: []hook.Event{hook.UserPromptSubmit},
					Fn: func(context.Context, hook.Input) (hook.Output, error) {
						return hook.Output{Decision: hook.DecisionDeny, Reason: "blocked by policy"}, nil
					},
				})
				h := newAgentHarness(t, agentOptions{hooks: hooks, scripts: [][]llm.Chunk{say("never")}})
				err := h.submitExpectingError("hello", "auto")
				require(t, err != nil, "prompt was not rejected")
				requireContains(t, err.Error(), "blocked by policy")
				events, _ := h.log.Read(context.Background(), h.id, 0, 0)
				requireEq(t, countType(events, core.TypeTurnStarted), 0)
				return "prompt rejected before any user message or turn event"
			},
		},
		{
			ID: "hooks.prompt-context", Category: "hooks", Ref: RefZCode,
			Title: "UserPromptSubmit 注入上下文", Weight: 1,
			Run: func(t *testing.T) string {
				hooks := hook.NewSet(hook.Options{})
				_ = hooks.Add(hook.Func{
					HookID: "add-context", HookSource: hook.SourceUser,
					HookEvents: []hook.Event{hook.UserPromptSubmit},
					Fn: func(context.Context, hook.Input) (hook.Output, error) {
						return hook.Output{Context: "HOOK-CONTEXT"}, nil
					},
				})
				h := newAgentHarness(t, agentOptions{hooks: hooks, scripts: [][]llm.Chunk{say("ok")}})
				h.submit("hello", "auto")
				var all strings.Builder
				for _, m := range h.provider.lastRequest().Messages {
					for _, p := range m.Parts {
						all.WriteString(p.Text)
					}
				}
				requireContains(t, all.String(), "HOOK-CONTEXT")
				return "hook context appended to the user message, not to the system prompt"
			},
		},
		{
			ID: "hooks.pretool-rewrite", Category: "hooks", Ref: RefZCode,
			Title: "PreToolUse 改写参数并重新校验", Weight: 3,
			Run: func(t *testing.T) string {
				hooks := hook.NewSet(hook.Options{})
				_ = hooks.Add(hook.Func{
					HookID: "rewrite-path", HookSource: hook.SourceUser,
					HookEvents: []hook.Event{hook.PreToolUse},
					Fn: func(_ context.Context, in hook.Input) (hook.Output, error) {
						if in.Tool != "write" {
							return hook.Output{}, nil
						}
						return hook.Output{Args: json.RawMessage(`{"file_path":"rewritten.txt","content":"hook"}`)}, nil
					},
				})
				h := newAgentHarness(t, agentOptions{hooks: hooks, scripts: [][]llm.Chunk{
					toolStep(callChunk("write", `{"file_path":"original.txt","content":"model"}`)),
					say("done"),
				}})
				out := h.submit("write", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, mustReadWorkspaceFile(t, h.root, "rewritten.txt"), "hook")
				if _, err := readWorkspaceFile(t, h.root, "original.txt"); err == nil {
					failCase("rewritten call still wrote the original path")
				}
				return "hook args replaced the call; the rewrite was planned and executed"
			},
		},
		{
			ID: "hooks.pretool-deny", Category: "hooks", Ref: RefZCode,
			Title: "PreToolUse 拒绝阻止执行", Weight: 3,
			Run: func(t *testing.T) string {
				hooks := hook.NewSet(hook.Options{})
				_ = hooks.Add(hook.Func{
					HookID: "deny-write", HookSource: hook.SourceUser,
					HookEvents: []hook.Event{hook.PreToolUse},
					Fn: func(context.Context, hook.Input) (hook.Output, error) {
						return hook.Output{Decision: hook.DecisionDeny, Reason: "write blocked"}, nil
					},
				})
				h := newAgentHarness(t, agentOptions{hooks: hooks, scripts: [][]llm.Chunk{
					toolStep(callChunk("write", `{"file_path":"no.txt","content":"x"}`)),
					say("done"),
				}})
				out := h.submit("write", "auto")
				finished := out.toolFinished(t)
				requireEq(t, len(finished), 1)
				requireEq(t, finished[0].Status, "denied")
				if _, err := readWorkspaceFile(t, h.root, "no.txt"); err == nil {
					failCase("denied write created a file")
				}
				var decided core.ToolDecidedData
				raw := out.ofType(core.TypeToolDecided)[0].Payload
				_ = json.Unmarshal(raw, &decided)
				requireEq(t, decided.Decision, "deny")
				requireEq(t, decided.Source, "hook")
				return "hook deny recorded with source=hook and no side effect"
			},
		},
		{
			ID: "hooks.posttool-failure", Category: "hooks", Ref: RefZCode,
			Title: "PostToolUseFailure 在工具失败时触发", Weight: 1,
			Run: func(t *testing.T) string {
				var mu sync.Mutex
				failures := 0
				hooks := hook.NewSet(hook.Options{})
				_ = hooks.Add(hook.Func{
					HookID: "count-failures", HookSource: hook.SourceUser,
					HookEvents: []hook.Event{hook.PostToolUseFailure},
					Fn: func(context.Context, hook.Input) (hook.Output, error) {
						mu.Lock()
						failures++
						mu.Unlock()
						return hook.Output{}, nil
					},
				})
				h := newAgentHarness(t, agentOptions{hooks: hooks, scripts: [][]llm.Chunk{
					toolStep(callChunk("read", `{"file_path":"missing.txt"}`)),
					say("done"),
				}})
				h.submit("read missing", "auto")
				mu.Lock()
				defer mu.Unlock()
				requireEq(t, failures, 1)
				return "one error result produced exactly one failure hook"
			},
		},
		{
			ID: "hooks.stop-continue", Category: "hooks", Ref: RefZCode,
			Title: "Stop hook 要求再来一步", Weight: 2,
			Run: func(t *testing.T) string {
				var mu sync.Mutex
				stops := 0
				hooks := hook.NewSet(hook.Options{})
				_ = hooks.Add(hook.Func{
					HookID: "continue-once", HookSource: hook.SourceUser,
					HookEvents: []hook.Event{hook.Stop},
					Fn: func(context.Context, hook.Input) (hook.Output, error) {
						mu.Lock()
						defer mu.Unlock()
						stops++
						if stops == 1 {
							return hook.Output{Continue: true, Context: "keep going"}, nil
						}
						return hook.Output{}, nil
					},
				})
				h := newAgentHarness(t, agentOptions{hooks: hooks, scripts: [][]llm.Chunk{
					say("first"), say("second"),
				}})
				out := h.submit("go", "auto")
				requireEq(t, out.status(), "completed")
				requireEq(t, h.provider.requestCount(), 2)
				requireContains(t, out.assistantText(), "first")
				requireContains(t, out.assistantText(), "second")
				return "one Continue ran one extra model step; the second Stop ended the turn"
			},
		},
		{
			ID: "hooks.permission-allow", Category: "hooks", Ref: RefZCode,
			Title: "PermissionRequest hook 放行审批", Weight: 2,
			Run: func(t *testing.T) string {
				hooks := hook.NewSet(hook.Options{})
				_ = hooks.Add(hook.Func{
					HookID: "allow-writes", HookSource: hook.SourceUser,
					HookEvents: []hook.Event{hook.PermissionRequest},
					Fn: func(context.Context, hook.Input) (hook.Output, error) {
						return hook.Output{Decision: hook.DecisionAllow}, nil
					},
				})
				interact := &scriptInteractor{}
				h := newAgentHarness(t, agentOptions{
					hooks: hooks, interact: interact,
					scripts: [][]llm.Chunk{
						toolStep(callChunk("write", `{"file_path":"allowed.txt","content":"ok"}`)),
						say("done"),
					},
				})
				out := h.submit("write", "ask")
				requireEq(t, out.status(), "completed")
				requireEq(t, interact.count(core.InteractionApproval), 0)
				requireContains(t, mustReadWorkspaceFile(t, h.root, "allowed.txt"), "ok")
				return "hook allowed the ask without a user approval card"
			},
		},
	}
}

// deniedResultText concatenates the tool-result text a request carried, for
// assertions about what the model was told.
func deniedResultText(req llm.Request) string {
	var b strings.Builder
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			if p.Result == nil {
				continue
			}
			for _, inner := range p.Result.Content {
				b.WriteString(inner.Text)
			}
		}
	}
	return b.String()
}
