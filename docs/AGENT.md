# Agent 运行时总览

Poietica 不自带 JavaScript agent，也没有 CLI。agent 是 `internal/agent` 下的
纯 Go 运行时，按 [ZCode](https://github.com/zai-org/ZCode) 的 agent 子系统分层
复刻：事件溯源会话、Turn 状态机、工具契约与调度、权限协商、上下文分层、压缩、
子代理、Hook、MCP、Skill、项目记忆和后台任务。

完整设计、每个模块的职责和文件地图见
[AGENT-ARCHITECTURE.md](AGENT-ARCHITECTURE.md)。本文只给总览。

---

## 包结构

```
internal/agent
├── engine.go / run.go / host.go     Engine 门面、live run、runtime.Host
├── child.go / subagent.go           子代理嵌套 runtime、agent_task
├── interactions.go                  submit_plan / ask_user
├── core/                            事件、投影、Turn 状态机、调度器、错误
├── session/                         事件日志、fork/rewind、检查点
├── runtime/                         Turn 循环、流消费、工具注入、goal/title
├── execution/                       工具执行管线、读状态、artifact
├── permission/                      同步策略、broker、规则
├── context/                         Section、环境、AGENTS.md、token 估算
├── compact/                         microcompact、摘要压缩、boundary
├── subagent/                        定义、策略、Manager、生命周期
├── hooks/                           生命周期 Hook、工作区信任
├── mcp/                             stdio JSON-RPC、工具注册
├── skills/                          技能加载、listing、skill 工具
├── memory/                          项目记忆索引、recall、提取
├── tasks/                           后台任务、<task-notification>
├── model/                           模型角色、重试、收集、摘要
└── providers/                       OpenAI / Anthropic / Demo
```

依赖方向：`app → agent → runtime → execution/compact/context/permission/... →
core/domain`。`core` 不依赖 provider/store/UI；`execution` 不依赖 runtime；
`subagent` 通过 `Runner` 接口拿到子循环，不反向依赖 runtime。

---

## 一次 Turn

```
SendWithIntent
  ├─ 持久化 user message
  ├─ 空闲：start → liveRun → runLoop
  └─ 忙：follow-up 入队 / steer 置位
        │
        ▼
runtime.Run
  TurnMachine.Start
  ├─ Gather：消息 → provider 消息 → auto compact → system prompt → model
  ├─ Stream：text / reasoning / tool deltas → live assistant → 持久化
  ├─ 无工具：ConsumeSteer? 继续 : Complete
  └─ 有工具：
       ScheduleTools（依赖拓扑 + 只读并行 / 写串行）
       Executor.ExecuteSchedule
         PreToolUse hook → PermissionService → Broker(ask)
         → 执行 → PostToolUse hook → 输出结算
       每个 call 写 tool result → AggregateResults → 下一轮
```

TurnPhase 与 ZCode 对齐：`idle → processing_input → awaiting_model_response →
streaming → scheduling_tools → executing_tools → aggregating_results →
awaiting_model_response / completing`，等待审批进入 `awaiting_permission`，
失败进入 `error`。

---

## 事件与会话

所有运行事实写入 append-only 的 `session_events`：

- Session / Turn / Message / Model / Tool / Permission / Compact / Subagent /
  System 九族事件；
- `(session_id, sequence)` 唯一，sequence 在事务内分配；
- `core.Reducer` 是纯函数，事件日志 → `SessionProjection`；
- UI 实时快照读 `Engine.Snapshot`，历史与恢复读投影/消息表。

SQLite 迁移 4 还包含 `session_checkpoints`、`permission_rules`、
`runtime_tasks`、`session_meta`。`messages` 仍是 UI 渲染的物化对话，事件日志
是运行事实，两者不互相替代。

`session.Manager` 提供 Create / Resume / Fork / Rewind；`CheckpointService`
提供工作区文件快照与保守恢复。

---

## 工具与权限

工具契约（`internal/tools.Tool`）声明 schema、只读/并发安全、破坏性、副作用
范围、权限能力、风险、超时、输出上限和来源。权限层只读契约，不按工具名分支。

调度规则：

1. 依赖先拓扑排序，环直接拒绝；
2. 只读且 concurrent-safe 的调用可以并行；
3. 写、shell、破坏性、非并发安全调用各自串行；
4. 每个 call 必须有结果；取消/跳过也要合成结果，避免 dangling tool call。

执行管线：

```
allowlist → PreToolUse hook → PermissionService.Decide
  allow → 执行
  deny  → 结构化拒绝
  ask   → Broker → UI 审批 → allow / modify / deny / escalate
→ 超时执行 → PostToolUse hook → 输出截断/artifact → read state
```

五种姿态：`plan / build / edit / yolo / guarded`。`AlwaysAsk` 永远优先；
`guarded` 会收紧 yolo 子代理；plan 父会话的子代理保持 plan。

---

## 上下文与压缩

`context.Builder` 生成结构化 Section：product prefix、identity、dynamic
behavior、environment、session context、AGENTS.md/CLAUDE.md、project memory、
skills、desktop、subagent、context management、date、extra system。每个
Section 有 stable/dynamic cache hint 和 token 估算。

压缩分两级：

1. **microcompact**：保留最新 N 条 tool result，旧的替换为占位符；原始
   transcript 不动。
2. **full compact**：超过阈值时用 compact 模型生成摘要，创建
   `CompactBoundary`；post-compact 顺序是 boundary → summary → 最近消息 →
   恢复上下文。摘要失败归一化为可重试错误，auto 最多 3 次。

---

## 子代理

`subagent.Definition` 声明 agentType、system prompt、工具池、权限模式、
maxTurns、background、readOnly、AGENTS.md 注入等。内置 Explore（只读）和
general-purpose。

`subagent.Manager` 管理 child session、前台/后台、停止、steer、transcript 和
任务通知。`agent/child.go` 的 `childHost` 用同一个 runtime 跑子循环：

- 独立内存历史，不建 sidebar 线程；
- 独立 tool pool + executor allowlist（双保险）；
- 前台审批代理回父会话，后台 fail-closed；
- 独立 compactor / max turns / usage；
- `Report` 把消息镜像到右侧 dock；
- 后台完成后通过 `<task-notification>` 注入父会话。

---

## 扩展面

- **Hooks**：Pre/PostToolUse、PostToolUseFailure、UserPromptSubmit、Stop、
  SubagentStart/Stop、Pre/PostCompact、PermissionRequest、SessionStart/End；
  工作区 hook 需要信任，变更后重新信任。
- **MCP**：stdio JSON-RPC，`initialize → tools/list → tools/call`；工具注册为
  `mcp__<server>__<tool>`；`Engine.ConnectMCP` 从 `mcp.servers` 设置异步连接。
- **Skills**：从 `.zcode/skills`、`.agents/skills`、`.claude/skills` 读取
  Markdown frontmatter；`skill` 工具按精确名字加载。
- **Memory**：每个工作区一个 Markdown 索引；提取、去重、recall、注入。
- **Tasks**：bash/agent/workflow 后台任务的唯一注册表；`task_stop` /
  `task_output` 模型工具；终态通知。
- **Model roles**：main / lite / compact / review / subagent；`model_role.*`
  设置覆盖；重试只发生在首个流事件之前。

---

## Engine API（UI 唯一入口）

```
Send / SendWithIntent / Retry / Stop / StopAll
Snapshot / Queued / Active
ResolveApproval / ResolvePlan / ResolveQuestion
Subagents / Subagent / CancelSubagent
Subscribe / SetArtifactsDir / SetHooks
```

`liveRun` 只保存在途状态；持久事实在 SQLite，事件事实在 `session_events`。
UI 不直接调用 runtime/execution/permission。

---

## ZCode 对应表（摘要）

| ZCode | Poietica |
| --- | --- |
| SessionEventStore + EventReducer | `core/event.go` + `core/projection.go` + `session/store.go` |
| TurnState / TurnMachine | `core/turn.go` |
| ToolScheduler | `core/schedule.go` |
| AgentRuntime / turn loop | `runtime/runtime.go` + `runtime/stream.go` |
| ContextBuilder | `context/*` |
| Compact（micro/full） | `compact/*` |
| PermissionService / Broker | `permission/service.go` + `permission/broker.go` |
| ToolExecutor | `execution/executor.go` |
| Subagent definitions / runner | `subagent/*` + `agent/child.go` |
| Hooks | `hooks/*` |
| MCP | `mcp/*` |
| Skills | `skills/*` |
| Memory | `memory/*` |
| RuntimeTaskRegistry | `tasks/*` |
| ModelRef / roles | `model/*` + `providers/*` |

不变量、失败语义、完整文件地图见
[AGENT-ARCHITECTURE.md](AGENT-ARCHITECTURE.md)。
