# Agent 架构（ZCode 的 Go 复刻）

本文描述 Poietica 的 agent 运行时。目标不是做一个“能调模型的循环”，而是把
[ZCode](https://github.com/zai-org/ZCode) 的 agent 子系统按模块完整复刻到 Go：
事件溯源、Turn 状态机、工具调度、权限协商、上下文分层、压缩、子代理、Hook、
MCP、Skill、项目记忆、后台任务、模型角色与会话恢复。

运行时**没有 CLI**。唯一调用方是 `internal/app` 里的桌面应用；`agent.Engine`
是 UI 与运行时之间的门面。

---

## 1. 分层与依赖方向

```
internal/app                 桌面 UI、插件、SQLite store
      │
      ▼
internal/agent               门面：Engine、runHost、childRunner、交互工具
      │
      ├── runtime            一个 Turn 的循环
      ├── execution          工具执行管线
      ├── subagent           子代理定义/策略/生命周期
      ├── compact            微压缩 + 摘要压缩
      ├── context            system/meta-user 上下文构建
      ├── permission         同步策略 + 异步 broker
      ├── hooks              生命周期 Hook + 工作区信任
      ├── model              模型角色、重试、收集
      ├── session            事件日志、会话管理、检查点
      ├── core               事件、投影、Turn 状态机、调度器、错误
      ├── mcp                MCP stdio 客户端与管理器
      ├── skills             提示词技能
      ├── memory             项目记忆
      ├── tasks              后台任务注册表与通知
      └── providers          OpenAI / Anthropic / Demo 传输
```

依赖是单向的：`app → agent → runtime → execution/compact/context/permission/... →
core/domain`。`core` 不导入 provider、store 或 UI；`execution` 不导入 runtime；
`subagent` 不导入 runtime（子循环通过 `Runner` 接口注入）。

---

## 2. 与 ZCode 模块的对应关系

| ZCode（`apps/zcode-cli/packages`） | Poietica（`internal/agent`） | 说明 |
| --- | --- | --- |
| `contracts/src/interfaces/session.port.ts` | `core/ids.go`, `core/event.go`, `core/projection.go` | 品牌 ID、SessionEvent、Projection |
| `contracts/src/events/session.events.ts` | `core/event.go` | 事件类型与 payload |
| `contracts/src/events/event-reducer.ts` | `core/projection.go` | 纯函数 Reducer |
| `core/src/agent/turn-state.ts` | `core/turn.go` | TurnPhase / TurnState |
| `core/src/agent/turn-machine.ts` | `core/turn.go` | 合法相位迁移 |
| `core/src/tool/scheduler.ts` | `core/schedule.go` | 依赖拓扑 + 并行分组 |
| `core/src/runtime.ts` | `runtime/runtime.go`, `runtime/stream.go` | 主循环、流消费、工具注入 |
| `core/src/runtime/agent-runtime.ts` | `runtime/runtime.go` | AgentRuntime |
| `core/src/runtime/methods/turn*.ts` | `runtime/runtime.go` | 模型步、工具步、结算 |
| `core/src/agent/message-history.ts` | `runtime/runtime.go` (`ToProviderMessages`) | 会话 → provider 消息 |
| `core/src/compact/*` | `compact/*` | micro / auto / summary / boundary |
| `core/src/context/*` | `context/*` | Section、cache hint、环境、AGENTS.md |
| `core/src/permission/service.ts` | `permission/service.go` | 同步 allow/ask/deny |
| `core/src/permission/broker.ts` | `permission/broker.go` | 异步协商、fail-closed |
| `core/src/tool/executor/*` | `execution/executor.go` | Hook → 权限 → 执行 → 结算 |
| `core/src/tool/executor/read-file-state` | `execution/readstate.go` | 读后编辑、未变更短路 |
| `core/src/tool/result-persistence-format.ts` | `execution/settle.go` | 输出截断与 artifact |
| `core/src/tool/handlers/*` | `internal/tools/builtin.go` + `execution` | 内置工具 |
| `core/src/hooks/*` | `hooks/hooks.go`, `hooks/trust.go` | Hook 事件、信任 |
| `core/src/subagent/*` | `subagent/*` + `agent/child.go` | 定义、策略、Manager、child runtime |
| `core/src/tool/handlers/agent.ts` | `agent/subagent.go` (`agent_task`) | 模型可见 Agent 工具 |
| `core/src/mcp/*` | `mcp/*` | stdio JSON-RPC、工具注册 |
| `core/src/skills/*` | `skills/*` | frontmatter、listing、skill 工具 |
| `core/src/memory/*` | `memory/*` | 索引、recall、提取、consolidate |
| `core/src/runtime-task/*` | `tasks/*` | 后台任务、终态通知 |
| `core/src/runtime/methods/title-generation` | `runtime/title.go` | 标题 sidecar |
| `core/src/runtime/methods/target-continuation-loop` | `runtime/goal.go` | Goal 校验与续跑 |
| `core/src/runtime/methods/steering.ts` | `runtime` + `Engine.SendWithIntent` | steer / follow-up |
| `core/src/agent/session-history-hydrator.ts` | `session/manager.go` | resume / fork / replay |
| `core/src/runtime/methods/rewind*` | `session/checkpoint.go` | 会话 rewind + 文件检查点 |
| `core/src/model/*` | `model/*`, `providers/*` | 模型角色、重试、流 |

---

## 3. 一次 Turn 的完整路径

```
用户消息
  │
  ▼
Engine.SendWithIntent
  ├─ 持久化 user message
  ├─ 线程空闲：start → liveRun → goroutine runLoop
  └─ 线程忙：follow-up 入队 / steer 置位
  │
  ▼
runLoop
  ├─ CreateRun
  ├─ newRunHost（runtime.Host 实现）
  └─ runtime.Run
       │
       ▼
     TurnMachine.Start
       │
       ├─ 1. Gather
       │    ├─ Host.Messages
       │    ├─ ToProviderMessages
       │    ├─ Compactor.Compact(auto)
       │    ├─ Host.SystemPrompt（context.Builder）
       │    └─ Model() → providers.Client
       │
       ├─ 2. Model step
       │    ├─ StartModelRequest
       │    ├─ StreamWithRetry
       │    ├─ consume：text/reasoning/tool deltas → Host live assistant
       │    ├─ FinishAssistant：持久化 assistant message
       │    └─ ModelComplete / usage
       │
       ├─ 3. 无工具调用
       │    ├─ ConsumeSteer? → 下一轮
       │    └─ Complete(success) → Outcome
       │
       └─ 4. 有工具调用
            ├─ ScheduleTools（core.Scheduler）
            ├─ StartToolExecution
            ├─ Executor.ExecuteSchedule
            │    ├─ PreToolUse hooks
            │    ├─ PermissionService.Decide
            │    ├─ ask → Broker → UI approval → allow/deny/modify
            │    ├─ 工具超时执行
            │    ├─ PostToolUse / PostToolUseFailure hooks
            │    └─ 输出结算 / artifact / read state
            ├─ 每个 call 写 tool result message
            ├─ AggregateResults
            └─ 回到 2
```

### 3.1 TurnPhase

`core.TurnPhase` 与 ZCode 一致：

`idle → processing_input → awaiting_model_response → streaming →
scheduling_tools → executing_tools → aggregating_results →
awaiting_model_response / completing`，错误进入 `error`，等待审批进入
`awaiting_permission`。

`TurnMachine` 只允许合法迁移；非法迁移返回 `ErrInvalidTurnPhase`。runtime 在
模型请求、首个流事件、调度、执行、聚合、完成/失败时推进状态机，所以事件日志
里的相位是真实执行顺序，而不是事后推断。

### 3.2 流式工具调用

provider 的 tool-call 分片按 `index` 聚合：

- `EventToolCallStart`：Host 追加一个 tool-call part，记录 index → part 指针；
- `EventToolCallDelta`：只追加参数字符串；
- `EventToolCallEnd`：补齐 id/name/args，空参数归一为 `{}`。

assistant message 在流结束后整体持久化；工具执行期间通过
`Host.UpdateToolCall(assistantID, call)` 更新已存储消息里的 part 状态。

### 3.3 工具结果必须闭合

无论工具成功、失败、被拒绝、被取消还是未调度，runtime 都会为每个 tool call
写一条 tool result。`ExecuteSchedule` 对未执行的调用合成 `Skipped/Cancelled`
结果。这样下一次 provider 请求不会出现 dangling tool call。

### 3.4 Steer 与 follow-up

- **Steer**：`SendWithIntent(..., IntentSteer)` 只设置 `liveRun.steer`。runtime
  在“模型没有请求工具”时调用 `Host.ConsumeSteer()`；置位则继续下一轮，下一轮
  会重新读取消息表，因此插话内容进入请求。
- **Follow-up**：线程忙时消息进入 `queue[threadID]`；`finish` 在关闭当前 run
  后启动下一条。
- 读取消息和清除 steer 标志在同一个 engine 锁内完成，避免“消息已写入但本轮
  没看到、下一轮也不再看”的竞态。

### 3.5 取消

`Stop` 取消 run context。runtime 在循环顶部、流读取、工具执行和审批等待中
都能观察到取消：

- 保留已持久化的 partial assistant；
- 未完成的工具收到取消结果；
- run 记录 `cancelled`；
- 不删除任何消息。

---

## 4. 事件溯源会话

### 4.1 事件

`core.Event` 是 append-only：

```go
type Event struct {
    ID, SessionID, TurnID string
    Type                  EventType
    Timestamp             time.Time
    TraceID               string
    Sequence              int64
    Payload               json.RawMessage
    Visibility, Source    string
}
```

事件族覆盖：

- Session：created / resumed / forked / compacted / ended
- Turn：started / input / complete / error / steer queued/drained/rejected/discarded
- Message：user / assistant / system
- Model：selected / request / streaming / complete / error
- Tool：scheduled / started / progress / result / error / batch complete / skipped
- Permission：requested / resolved / denied
- Compact：started / progress / boundary / summary / completed / failed / microcompact
- State：rewind / checkpoint
- Subagent：spawned / message / stopped
- System：interrupt / cancel / resume / error / hook result

`Sequence` 由 `session.SQLiteEventStore.Append` 在同一事务里分配；同一 session
严格有序。`EventStore` 是端口，SQLite 与内存实现可互换。

### 4.2 Projection

`core.Reducer` 是纯函数：同一事件日志永远得到同一投影。投影包含：

```go
type SessionProjection struct {
    ID, Mode, Status
    TurnCount, TotalTokenCount, ContextUsed, ContextWindow
    PendingPermissions []PendingPermission
    PendingSteerInputs []PendingSteerInput
    ActiveToolCalls    []ActiveToolCall
    CurrentTurnID
    LastError
}
```

UI 的实时快照读 `Engine.Snapshot`；历史/恢复读投影。两者都来自同一份事件语义。

### 4.3 SQLite 表

迁移 4 新增：

| 表 | 用途 |
| --- | --- |
| `session_events` | append-only 事件日志，`(session_id, sequence)` 唯一 |
| `session_checkpoints` | 消息锚点的文件快照元数据 |
| `permission_rules` | project/session/global 的 allow/ask/deny 规则 |
| `runtime_tasks` | 后台任务（bash/agent/workflow） |
| `session_meta` | prompt snapshot、read state 等会话级元数据 |

`messages` 仍是 UI 渲染的物化对话；事件日志是运行事实，二者不互相替代。

### 4.4 Resume / Fork / Rewind

- `session.Manager.Resume`：读取线程和事件；老线程没有日志时补一条
  `session_created`，保证投影统一。
- `Fork`：复制线程与消息到 `upToSeq`，写 `session_forked` 记录 parent/fork
  point；不克隆父事件日志（克隆会在新 ID 下制造两份会分叉的同一事实）。
- `RewindConversation`：删除 `seq` 之后的消息，写 `rewind_triggered`；事件
  日志本身不删除，保留审计。
- `CheckpointService`：把工作区文件复制到数据目录（跳过 `.git`、`node_modules`
  等和超大文件），`Restore` 覆盖回去。它是保守恢复：不删除检查点之后新建的文件。

---

## 5. 工具系统

### 5.1 工具契约

`internal/tools.Tool` 是唯一契约，权限层从不按工具名分支：

```go
type Tool struct {
    Name, Description string
    Parameters        json.RawMessage
    Safety            domain.Safety
    ReadOnly          bool
    ConcurrentSafe    bool
    RequiresRead      bool
    Destructive       bool
    DestructiveFunc   func(args json.RawMessage) bool
    SideEffect        string // none/session/workspace/system/network
    Permission        string // read/edit/shell/network/plugin/interaction/task
    Risk              string // low/medium/high/critical
    AlwaysAsk         bool
    MaxOutput         int
    Timeout           time.Duration
    Source            string
    Run               func(ctx, args, Env) (string, error)
}
```

`Registry` 线程安全；插件工具和 MCP 工具与内置工具进入同一个注册表，因此权限、
Hook、超时、输出上限、子代理策略对它们完全一致。

### 5.2 调度器

`core.Scheduler`：

1. 校验依赖存在且无环（Kahn 拓扑分层）；
2. 同一层内，`ReadOnly && ConcurrentSafe && !Destructive` 的调用合并为并行组；
3. 写、shell、破坏性、非并发安全的调用各自单独成组；
4. 依赖永远落在更早的组；
5. 返回 `ParallelGroups` 与 `ExecutionOrder`，执行器必须消费分组，不能退化成
   一次性全量并行。

### 5.3 执行管线

`execution.Executor.Execute` 的顺序：

```
allowlist（子代理策略）
  → 查工具 / 校验 JSON
  → PreToolUse hooks（可 deny / 改参数）
  → PermissionService.Decide
      allow → 执行
      deny  → 结构化拒绝
      ask   → Broker.Request → UI 审批
                allow / modify / deny / escalate
  → RequiresRead 检查（可选，默认关闭以兼容旧行为）
  → 带超时执行
  → PostToolUse / PostToolUseFailure hooks
  → 输出结算：MaxOutput、artifact、display
  → 更新 read state（read 标记、write/edit 失效）
```

`execution.Result` 包含 `Success/Denied/Cancelled/Skipped/Output/Display/Error/
ArtifactPath/Truncated/DurationMS/Decision/RuleID`。

### 5.4 读状态与 artifact

- `ReadState` 记录 path、hash、size、mtime。写入/编辑后失效，下一次编辑必须先读。
- 超过 `MaxOutput` 的输出写到 `<data>/artifacts/<call>.txt`，模型看到预览 + 路径；
  原始输出不进入上下文。

### 5.5 内置工具

`internal/tools/builtin.go`：`read_file`、`write_file`、`edit_file`、
`list_directory`、`search_files`、`run_command`、`git_status`、`git_diff`。
`internal/agent` 额外注册：`agent_task`、`task_stop`、`task_output`、
`submit_plan`、`ask_user`。
`skills.Tool` 注册 `skill`；MCP 管理器注册 `mcp__<server>__<tool>`。

---

## 6. 权限：Service 与 Broker 分离

### 6.1 同步策略

`permission.Service.Decide(mode, capability, input)` 的优先级：

1. 持久化规则（project/session/global，最具体优先）；
2. `DisallowedTools` → deny；
3. `AlwaysAsk` → ask；
4. `AllowedTools` → allow；
5. 协作姿态矩阵。

| 姿态 | 只读 | 工作区写 | shell/副作用 | 破坏性 | AlwaysAsk |
| --- | --- | --- | --- | --- | --- |
| plan | allow | deny | deny | deny | ask |
| build | allow | ask | ask | ask | ask |
| edit | allow | allow | ask | ask | ask |
| yolo | allow | allow | allow | allow | ask |
| guarded | allow | allow | allow | ask | ask |

`guarded` 下 yolo 子代理会被收紧为 guarded；plan 父会话的子代理始终 plan。

### 6.2 异步 Broker

`permission.Broker` 保存 pending 请求和应答 channel：

- `Request(ctx, req)` 发布并等待；
- `Resolve(id, resolution)` 应答；
- ctx 取消时移除 pending，返回 deny + ctx.Err；
- `DenyAll` 是 fail-closed 默认实现，headless/后台不会悬挂。

桌面端由 `runHost.requestPermission` 实现 BrokerPort：写 `approvals` 行、设置
`liveRun.pending`、状态切到 `waiting_approval`、等待 `ResolveApproval`。审批
结果映射为 allow/deny；`Always allow in this project` 通过
`permission_rules` 落盘，后续命中直接 allow。

---

## 7. 上下文构建

`context.Builder` 输出结构化 Section，每个 Section 有 source、注入目标
（system/meta_user）、cache hint（stable/dynamic）、字符数、token 估算。

Section 顺序：

1. product prefix
2. agent identity（固定 `poietica-agent`）
3. dynamic behavior（不要臆造事实、先读后改、破坏性操作先确认、引用
   `file_path:line_number`）
4. environment（cwd、platform、shell、model、git 快照）
5. session context（协作姿态、goal、context window）
6. user instructions（AGENTS.md / CLAUDE.md，向上查找，命中即停）
7. project memory（meta_user）
8. skills listing（meta_user）
9. desktop context（meta_user）
10. subagent profile / notes
11. context management（压缩与 artifact 说明）
12. current date（meta_user）
13. user extra system prompt

stable 与 dynamic 分开拼接，stable 作为第一个 system message 带
`cache_control: ephemeral`；meta_user 作为 user 前缀消息。当前 provider 适配层
把 meta_user 合并进 system 字符串，但 builder 的结构已经保留，后续可以无损切换
到多段 system。

`EstimateTokens` 统一使用 `ceil(runes/3)`；provider 返回 usage 时以 usage 为准。

---

## 8. 压缩

### 8.1 触发

- **auto**：每次模型请求前，估算 token ≥
  `(window - reservedOutput - buffer) * threshold`；
- **manual**：用户主动压缩；
- **reactive**：provider 报 context overflow；runtime 捕获 `context + too long/
  overflow/maximum/exceed/length/window` 类错误，压缩一次后重试该模型步；
- **partial**：从某条消息开始总结；
- **session_memory**：用会话记忆替代摘要。

### 8.2 顺序

1. 先做 **microcompact**：保留最新 N 条 tool result，旧的替换为
   `[earlier tool output compacted: name (N bytes)...]`；原始 tool part 不动。
2. 仍超预算才做 **full compact**：
   - 运行 `PreCompact` hook（预留）；
   - 构造摘要 prompt；
   - 调 compact 模型，只跑一轮，不执行工具；
   - 清洗 `<analysis>` / `<summary>`；
   - 生成 `CompactBoundary`；
   - post-compact 顺序：boundary → summary → 保留的最近消息 → 恢复上下文。
3. 摘要为空、prompt-too-long、网络失败 → 归一化为可重试错误；auto 最多 3 次。

`CompactBoundary` 记录 trigger、tokens before/after、messages before/after、
kept/dropped 范围。UI 可以据此画出“这里发生了压缩”，resume 只加载 boundary
之后的 active chain。

---

## 9. 子代理

### 9.1 定义

`subagent.Definition` 字段与 ZCode 对齐：

`agentType`、`whenToUse`、`systemPrompt`、`tools`、`disallowedTools`、
`modelRole`、`permissionMode`、`maxTurns`、`background`、`readOnly`、
`injectAgentsMD`、`isolation`、`source`、`skills`、`mcpServers`。

内置：

- **Explore**：只读，工具为 read/list/search/git/run_command，`maxTurns=10`，
  不注入 AGENTS.md；
- **general-purpose**：`tools=["*"]`，禁止递归和交互工具，`maxTurns=30`，
  注入 AGENTS.md。

### 9.2 工具池策略

`subagent.Policy` 在 registry 边界强制过滤：

- 全局禁止：`agent_task`、`ask_user`、`submit_plan`、`task_stop`、`send_message`；
- `permission=="interaction"` 一律禁止；
- `ReadOnly` 子代理只能拿到只读且非破坏性的工具；
- `tools=["*"]` 也要先减去 `disallowedTools` 和全局禁止集。

`execution.Config.AllowedTools` 是执行期的第二道闸门：即使模型猜到一个未暴露
的工具名，executor 也会拒绝。

### 9.3 生命周期

`subagent.Manager`：

- `Start` 创建 child session、注册 `tasks.Registry`、启动 goroutine；
- `Wait` 等待终态；
- `Stop` 取消；
- `Steer` / `DrainSteering` 在 child 的回合边界注入消息；
- `List` / `Get` 供右侧“子代理”dock 使用；
- `StopAll` 在退出时清理。

前台子代理由父 `agent_task` 调用等待结果；后台子代理立即返回
`async_launched`，父回合结束后仍可继续（`context.WithoutCancel`），完成时
`onSubagentEvent` 把 `<task-notification>` 注入父会话并在空闲时开新一轮。

### 9.4 子运行时

`agent/child.go` 的 `childHost` 实现 `runtime.Host`：

- 独立的内存消息历史（不建 sidebar 线程）；
- 独立 tool pool 与 permission mode；
- 审批代理回父会话的 approval 卡（前台）；后台 fail-closed；
- 独立 compactor、max turns、usage 记录；
- 每一步通过 `RunRequest.Report` 镜像到父 dock 的 transcript；
- `ConsumeSteer` 从 Manager 的 pending 队列取消息。

因此子代理不是“另一个 prompt 调用”，而是完整的嵌套 agent runtime。

---

## 10. Hooks

事件：`PreToolUse`、`PostToolUse`、`PostToolUseFailure`、`UserPromptSubmit`、
`Stop`、`SubagentStart/Stop`、`PreCompact/PostCompact`、`PermissionRequest`、
`SessionStart/End`。

`hooks.Runner`：

- 按注册顺序执行，每个 hook 有独立超时；
- PreToolUse 的 hook 错误按 fail-closed 处理（deny）；
- Post 系列 hook 错误只记录，不影响结果；
- `AdditionalContext` 拼接、`ModifiedInput` 替换、`DecisionDeny` 短路。

`hooks.TrustManager` 对工作区 hook 做“首次信任、变更后重新信任”：
未信任或 hash 变化时拒绝执行。内置 hook 不需要信任。

---

## 11. MCP

`mcp.Manager`：

- `Add(ServerConfig)` 注册；
- `Connect` 启动 stdio 子进程，执行 `initialize` → `notifications/initialized`
  → `tools/list`；
- 每个工具注册为 `mcp__<server>__<tool>`，`Source="mcp:<server>"`，
  `SideEffect="network"`、`Permission="plugin"`；
- `Disconnect` 关闭进程并 `RemoveSource`；
- `Call` 解析命名空间后转发 `tools/call`；
- `Status` 返回连接状态与工具数。

`mcp.StdioClient` 是 newline-delimited JSON-RPC，带 60s 请求超时、进程退出清理、
pending 请求错误回填。`Engine.ConnectMCP` 从 `mcp.servers` 设置读取配置，在
应用启动时异步连接；单个 server 失败不影响启动。

---

## 12. Skills 与项目记忆

### 12.1 Skills

`skills.Registry` 从 `.zcode/skills`、`.agents/skills`、`.claude/skills` 读取
`*.md`，解析简单 frontmatter（`name`、`description`、`tools`）。`Listing()`
生成模型可见的技能清单；`skills.Tool` 提供只读的 `skill` 工具，按精确名字加载
正文。技能是提示词，不是可执行插件。

### 12.2 项目记忆

`memory.Store` 每个工作区一个 Markdown 索引：

- `Extract` 从用户消息里提取显式的偏好/约束/决策候选；
- `Append` 去重、限长、落盘；
- `Recall` 用关键词重叠选相关条目；
- `Consolidate` 去近重复；
- `PromptBlock` 注入 system prompt。

记忆是用户可见、可编辑的文本，不存密钥，不把模型自己的断言当事实。

---

## 13. 模型层

`model.Resolver` 解析角色：

| Role | 优先级 |
| --- | --- |
| main | 线程 profile → `model_role.main` → active profile |
| lite | `model_role.lite` → active |
| compact | `model_role.compact` → active |
| review | `model_role.review` → active |
| subagent | `model_role.subagent` → active |

`model.Stream` 在首个事件前重试 429/5xx/网络错误，指数退避；一旦开始流式输出，
错误交给 runtime，不静默重放。`model.Collect` 用于摘要、标题、goal 校验等
sidecar。`model.Summarizer` 适配 `compact.Summarizer`。

`providers` 负责具体协议：

- OpenAI-compatible `/chat/completions` SSE；
- Anthropic Messages SSE（text/thinking/tool_use）；
- Demo 离线 provider；
- `StreamWithRetry`。

---

## 14. 后台任务与通知

`tasks.Registry` 是 bash/agent/workflow 后台工作的唯一事实源：

- `Add`、`Progress`、`Finish`、`Stop`、`List`、`Get`；
- 每个任务有 `Stop` 控制器、输出路径、usage、tool uses；
- `Subscribe` 供 UI/父会话观察；
- `FormatNotification` 生成 ZCode 形状的 `<task-notification>`（task-id、
  tool-use-id、output-file、status、summary、note、result、usage）。

`onSubagentEvent` 只对终态、后台子代理发一次通知，避免重复。

---

## 15. Engine 门面

`agent.Engine` 保持 UI 需要的 API 不变：

```
Send / SendWithIntent / Retry / Stop / StopAll
Snapshot / Queued / Active
ResolveApproval / ResolvePlan / ResolveQuestion
Subagents / Subagent / CancelSubagent
Subscribe / SetArtifactsDir / SetHooks
```

内部新增：

- `sessions *session.Manager`：事件日志；
- `permissions *permission.Service`、`rules permission.RuleStore`；
- `tasks *tasks.Registry`；
- `subagentsMgr *subagent.Manager`、`subagentDefs *subagent.Registry`；
- `skills *skills.Registry`、`memory *memory.Store`、`mcp *mcp.Manager`。

`liveRun` 只保存在途状态：partial assistant、tool index、pending approval、
plan/question channel、steer flag、cancel。持久事实在 SQLite；事件事实在
`session_events`；UI 只读快照或消息表。

---

## 16. 文件地图

| 文件 | 职责 |
| --- | --- |
| `internal/agent/engine.go` | Engine、liveRun、队列、审批、快照、事件接线 |
| `internal/agent/run.go` | runLoop：调用 runtime，落终态 |
| `internal/agent/host.go` | `runHost`：runtime.Host 的主线程实现 |
| `internal/agent/child.go` | `childRunner` / `childHost`：子代理嵌套 runtime |
| `internal/agent/prompt.go` | context.Builder 接线、provider 消息、旧压缩兼容 |
| `internal/agent/subagent.go` | `agent_task` 工具、Manager 调用、后台通知 |
| `internal/agent/subagents.go` | dock 的 SubagentSession 投影 |
| `internal/agent/interactions.go` | `submit_plan` / `ask_user` |
| `internal/agent/core/event.go` | 事件词汇与 payload |
| `internal/agent/core/projection.go` | Reducer / SessionProjection |
| `internal/agent/core/turn.go` | TurnPhase / TurnState / TurnMachine |
| `internal/agent/core/schedule.go` | 工具调度器 |
| `internal/agent/core/toolorder.go` | assistant part 的 provider 顺序、tool 索引 |
| `internal/agent/core/errors.go` | CoreError 分类 |
| `internal/agent/session/store.go` | SQLite/Memory EventStore、CheckpointStore |
| `internal/agent/session/manager.go` | Create/Resume/Fork/List/Rewind |
| `internal/agent/session/checkpoint.go` | 工作区快照与恢复 |
| `internal/agent/runtime/runtime.go` | 主循环、Host 接口、压缩接线 |
| `internal/agent/runtime/stream.go` | 流消费、工具执行与结果注入 |
| `internal/agent/runtime/history.go` | cache-aware MessageHistory、orphan tool 清理 |
| `internal/agent/runtime/goal.go` | Goal 校验与续跑提醒 |
| `internal/agent/runtime/title.go` | 标题生成 sidecar |
| `internal/agent/runtime/reminders.go` | system-reminder 文案 |
| `internal/agent/execution/executor.go` | 工具执行管线 |
| `internal/agent/execution/scheduler.go` | 分组执行、取消补齐 |
| `internal/agent/execution/readstate.go` | 读状态 |
| `internal/agent/execution/settle.go` | 输出结算/artifact |
| `internal/agent/execution/toolsearch.go` | 延迟工具目录检索 |
| `internal/agent/permission/service.go` | 同步策略 |
| `internal/agent/permission/broker.go` | 异步 broker |
| `internal/agent/permission/rules.go` | 规则持久化 |
| `internal/agent/hooks/hooks.go` | Hook runner |
| `internal/agent/hooks/trust.go` | 工作区信任 |
| `internal/agent/context/*` | 上下文 Section、环境、指令 |
| `internal/agent/compact/*` | micro/auto/summary/boundary |
| `internal/agent/subagent/*` | 定义、策略、Manager |
| `internal/agent/mcp/*` | stdio 客户端、管理器 |
| `internal/agent/skills/*` | 技能加载、listing、工具 |
| `internal/agent/memory/*` | 记忆索引、recall、提取 |
| `internal/agent/tasks/*` | 后台任务、通知 |
| `internal/agent/model/*` | 角色、重试、收集、摘要 |
| `internal/agent/providers/*` | OpenAI/Anthropic/Demo 传输 |

---

## 17. 不变量

1. **事件不可变**：事件只追加；投影是纯函数；同一日志得到同一状态。
2. **一个 run 只写自己的 live assistant**；消息先落库，再发布完成快照。
3. **tool call 与 tool result 成对**：任何路径都为每个 call 生成结果。
4. **权限只看契约**：`permission.Service` 不 switch 工具名。
5. **子代理策略在执行期强制**：模型可见工具列表和 executor allowlist 双保险。
6. **取消保留现场**：partial assistant 和已完成工具结果不删除。
7. **压缩有损但可观测**：boundary 必须进入事件日志，UI 能区分展示历史与
   provider active context。
8. **runtime 不依赖 UI**：所有重绘通过 Host/Engine.Subscribe。
9. **后台任务有唯一注册表**：状态、停止、通知都从 `tasks.Registry` 派生。
10. **fail-closed**：没有交互客户端、hook 失败、未知工具、坏 JSON 都不会悬挂
    或静默执行。

---

## 18. 当前实现边界

已经落地：

- 事件日志 + 投影 + SQLite 持久化；
- Turn 状态机驱动的主循环；
- 流式文本/推理/工具调用；
- 工具调度（并行只读、串行写）、权限、审批、Hook、artifact、读状态；
- microcompact + 模型摘要 full compact + boundary；
- 子代理定义、策略、前台/后台、嵌套 runtime、transcript、steer、通知；
- MCP stdio 客户端、工具注册、生命周期；
- Skill 加载与 `skill` 工具；
- 项目记忆索引/recall/提取；
- 后台任务注册表与 `<task-notification>`；
- 模型角色、重试、摘要、标题、goal 校验；
- 会话 fork/rewind/checkpoint；
- 微架构：MessageHistory、part 排序、orphan tool 清理、tool search、
  摘要重试、环境快照缓存。

保留为扩展点（接口已存在，未接 UI）：

- MCP server 设置页；
- 工作区 Hook 信任页；
- 手动/局部 compact 的 UI 入口；
- goal verifier 的自动续跑开关；
- worktree / remote 子代理隔离；
- session-memory compact；
- provider prompt cache 的细粒度控制。

这些不影响主循环的完整性：它们都是 `runtime`/`execution`/`subagent` 的注入点，
而不是循环本身。
