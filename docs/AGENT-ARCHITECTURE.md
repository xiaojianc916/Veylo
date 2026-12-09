# Agent 架构（ZCode 的 Go 复刻）

本文描述 Veylo 自研 agent 的当前架构。目标是把
[ZCode](https://github.com/zai-org/ZCode) 的 agent 子系统按模块复刻到 Go：
事件溯源、Turn 循环、工具契约、权限协商、上下文分区、压缩、子代理、后台任务、
Hook、MCP 工具接入、Skill、项目记忆和模型适配。

运行时**没有 CLI**。唯一调用方是桌面应用；`agent.Runtime` 是 UI 与运行时之间的门面。
依赖方向固定为：

```
internal/app ──► internal/agent ──► loop ──► exec / prompt / policy / tool / llm
                                   │
                                   ├── session ──► core / store
                                   └── tools / tasks / hook / change
```

`internal/agent` 不导入 `internal/app`、`mygo` 或 SQLite。所有持久化、进程、网络和
UI 交互都通过端口注入。

---

## 1. 包地图

| 包 | 职责 |
| --- | --- |
| `core` | 品牌 ID、消息/Part、事件词汇与 payload、交互契约、Todo、错误分类 |
| `store` | `EventLog` / `SnapshotStore` / `DraftStore` / `BlobStore` 端口与内存实现 |
| `session` | Actor（唯一事件写入者）、纯函数投影、恢复、订阅、fork/rewind、文件检查点 |
| `loop` | Turn/Step 循环、prompt 组装、流消费、压缩、输出续写、交互记录 |
| `exec` | 四阶段工具执行：prepare → approve → execute → settle |
| `tool` | `Spec`/`Plan`/`Run` 契约、注册表、冻结工具集、命名、schema 校验/归一、读状态 |
| `tools` | 内置工具：文件、搜索、shell、web、task、todo、plan、ask、skill、memory |
| `tasks` | 后台任务唯一注册表：shell/agent、状态、输出、停止、通知 |
| `policy` | 同步权限矩阵、持久化规则、结构化目标 |
| `policy/shellparse` | POSIX/PowerShell/cmd 解析、只读与写入目标判定 |
| `hook` | 生命周期 Hook runner、用户/工作区/插件来源、工作区信任 |
| `llm` | Provider 契约、流式聚合、停止原因、重试、限流、schema 方言、媒体加载 |
| `llm/openai` | Chat Completions 与 Responses |
| `llm/anthropic` | Messages API、thinking、prompt cache |
| `prompt` | 系统提示、环境/git/日期/上下文管理分区、历史修复、micro/summary 压缩 |
| `change` | 预映像、影子仓库快照、回滚验证 |
| `mcp`（`internal/plugin/mcp`） | MCP stdio/HTTP 客户端、管理器、工具注册 |
| `runtime_facade.go` | `Runtime.Open`：组装 actor、loop、executor、工具集与恢复 |

---

## 2. 一次 Turn 的路径

```
Submit(text, mode, workspace)
  │
  ▼
session.Actor
  ├─ turn.started（默认模型、工具集 digest、模型名→canonical 映射）
  ├─ loop.Engine.RunTurn
  │    ├─ 环境/git/日期/静态源 → prompt.Assemble
  │    ├─ 预算检查 → microcompact 或 summary compact
  │    ├─ llm.Provider.Stream（重试只发生在首个事件之前）
  │    ├─ 流式 text/reasoning/tool-call → 完整 assistant message
  │    ├─ 无工具调用：
  │    │    ├─ stop_reason=length → 续写提醒，最多 3 次
  │    │    ├─ Stop hooks → 可要求再跑一轮
  │    │    └─ 完成
  │    └─ 有工具调用：
  │         ├─ exec.prepare：schema 归一/校验 → Plan → PreToolUse → policy
  │         ├─ exec.approve：PermissionRequest hook → 批量审批 → 规则记忆
  │         ├─ exec.execute：Access 冲突分组并行；读/写/shell 各自成组
  │         └─ exec.settle：输出裁剪/artifact → PostToolUse(Failure) → tool.finished
  ├─ turn.ended（status/reason/code/usage/model）
  └─ 投影、快照、订阅推送
```

### 2.1 事件与投影

事件只追加。`Actor` 是唯一写入者，`Sequence` 在 actor 内分配。`core` 里的事件族覆盖：

- Session：created / forked / model_set / mode_set
- Turn：started / ended
- Message：user / assistant / reminder
- Tool：decided / started / finished
- Interaction：requested / resolved
- Compact：micro / boundary
- Change：recorded / restored
- Subagent：spawned / finished
- Recovery：applied

`session` 的 reducer 是纯函数：同一日志永远得到同一投影。`History` 是模型可见上下文
（boundary + summary + 后续消息），`Messages` 是 UI 完整时间线。

### 2.2 恢复

`Actor.Open` 读取日志；若最后一个 turn 没有 `turn.ended`，`recover` 会：

- 为缺少结果的 tool call 合成 `interrupted` 结果；
- 不重复执行已经 `tool.started` 的调用；
- 补写 `turn.ended`；
- 扫描 `subagent.spawned` 并恢复未完成的子会话；
- 记录 `recovery.applied`。

---

## 3. 工具系统

### 3.1 契约

```go
type Tool interface {
    Spec() Spec
    Plan(ctx, env, args) (Plan, error)
    Run(ctx, env, call, plan) (Result, error)
}
```

`Spec` 声明最大效果、超时、输出上限、是否 deferred；`Plan` 在执行前声明效果、结构化
目标、Access 键和回滚级别，`plan.Effects` 不得超过 `Spec.MaxEffects`。权限层从不按
工具名分支。

### 3.2 工具集

`tool.Resolve` 从注册表解析 allow/deny，分配冲突无关的模型名，并冻结 digest。每轮
重新解析，因此 MCP/插件工具变更在下一轮生效。工具超过 40 个时，非核心工具标记为
deferred，`tool_search` 按需返回 schema。

### 3.3 参数归一与校验

`tool.NormalizeArgs` 在 `ValidateSchema` 前运行：`"50"` → `50`、`"yes"` → `true`、
单元素数组解包。模型常见的类型漂移不会浪费一整轮。schema 校验覆盖 type、required、
additionalProperties、enum、const、边界、anyOf/oneOf/allOf。

### 3.4 执行管线

```
allowlist（子代理）
  → NormalizeArgs / ValidateSchema
  → Plan（效果必须在 Spec 内）
  → PreToolUse hooks（可 deny / 改参数，改写后重新校验与 Plan）
  → PermissionRequest hook（allow/deny）
  → policy.Decide（rules → mode 矩阵 → 边界）
  → ask：批量审批卡；remember 落规则；拒绝/取消补齐
  → 带超时执行
  → PostToolUse / PostToolUseFailure hooks
  → 输出裁剪、artifact、读状态
  → tool.finished（每个 call 恰好一次）
```

### 3.5 内置工具

| 工具 | 关键行为 |
| --- | --- |
| `read` | 2000 行默认、offset/limit、token 裁剪、空文件/越界提醒、未变更去重、相近文件名、图片 blob |
| `write` | read-before-write、stale 检测、原子写、保持编码/换行、diff |
| `edit` | 8 级匹配（exact/quote/行号前缀/转义/Unicode 转义/trim/缩进/块锚点）、replace_all、stale、diff |
| `apply_patch` | Add/Delete/Update/Move、上下文比对、全量预检后写入 |
| `glob` | `**`、`{a,b}`、按 mtime 排序、100 条上限 |
| `grep` | content/files/count、上下文、多行、type、head_limit/offset、大小写 |
| `shell` | 方言解析、只读目标、timeout、后台任务、进程树终止、输出上限 |
| `web_fetch` | http(s)、私网/元数据阻断、重定向逐跳校验、HTML→文本、缓存、大小/类型限制 |
| `web_search` | 查询、域名 allow/block、结果上限 |
| `task` | 前台/后台子代理 |
| `task_output` / `task_stop` | 统一任务注册表读取与终止 |
| `ask_user` / `submit_plan` | 持久化交互请求与结果 |
| `enter_plan_mode` / `exit_plan_mode` | 会话模式切换，plan 模式隐藏写工具并在策略层拒绝 |
| `todo` / `todo_read` | 完整列表写入、读取、投影与提醒 |
| `skill` | catalog 按需加载、相近名称建议、arguments |
| `memory` | user/project 作用域、write/append/read/list/search/delete、索引重建 |
| `tool_search` | deferred 工具检索 |

---

## 4. 权限

`policy.Decide` 的优先级：

1. 持久化规则（project/session/global，最具体优先）；
2. `DisallowedTools`；
3. `AlwaysAsk`；
4. `AllowedTools`；
5. 模式矩阵。

| 模式 | 只读 | 工作区写 | shell/副作用 | 破坏性 |
| --- | --- | --- | --- | --- |
| plan | allow | deny | deny | deny |
| ask | allow | ask | ask | ask |
| autoedit | allow | allow | ask | ask |
| auto | allow | allow | allow | allow |

`Access` 决定并行：同 key 且一方写、或任一方 Exclusive 则冲突。shell 永远 Exclusive。

---

## 5. Prompt

### 5.1 分区

`prompt` 输出：

1. 产品/身份前缀（app 提供；缺省用 `prompt.DefaultSystem`）
2. `# Environment`（cwd、git、platform、shell、OS、下载文件安全提示）
3. `# Model`（ID）
4. `# gitStatus`（分支、主分支、用户、clean/dirty、最近提交）
5. desktop 上下文（可选）
6. `# Context management`
7. 静态源（项目指令、memory 索引、skills catalog）
8. 历史（Repair 后）
9. 动态提醒（plan mode、上下文占用、剩余步数、todo、待审批、当前日期）

### 5.2 历史修复

`prompt.Repair` 保证每个 tool call 恰好一个 result，删除 orphan result。这是所有
provider 的协议不变量。

### 5.3 压缩

- **microcompact**：超过阈值时把旧的成功工具结果替换为
  `[old tool output omitted: name (N bytes, M parts)]`；保留最近 N 条，错误结果不压缩。
- **summary compact**：结构化摘要提示词（意图、概念、文件、错误、决策、用户约束、
  待办、下一步），清洗 `<analysis>/<summary>`，写 `compact.boundary`，保留最近消息，
  失败重试 3 次并缩小 keep。
- **reactive**：provider 报 context overflow 时强制 summary 一次并重试该模型步。

---

## 6. 子代理与后台任务

- `tools/task` 通过 `tool.Spawner` 创建子会话；前台等待报告，后台立即返回并以
  reminder 形式交付。
- app 的 spawner 应用子代理定义的 system prompt、模型角色、模式、步数和工具过滤；
  子代理模式与父模式取交集，禁止递归 spawn。
- `tasks.Registry` 是后台工作唯一事实源：Create/Attach/Finish/Progress/Stop/List/Output，
  输出写 `<dir>/<task>.log`，`FormatNotification` 生成 `<task-notification>`。
- Bash 后台使用独立进程组；停止时 Windows `taskkill /T`、POSIX 信号进程组。

---

## 7. Hooks

事件：`SessionStart/End`、`SubagentStart/Stop`、`UserPromptSubmit`、`PreToolUse`、
`PostToolUse`、`PostToolUseFailure`、`PermissionRequest`、`PreCompact`、`PostCompact`、
`Stop`。

- 每个 hook 独立超时，总预算 30s；PreToolUse 失败按来源升级为 ask/deny。
- 只有用户 hook 可以 Allow；Ask/Deny 永远取更严格者。
- PreToolUse 可改写参数；Post 系列失败只记录。
- 工作区 hook 受信任门控。

---

## 8. 模型层

- `llm.Provider` 统一 `Stream`，Chunk 包含 text/reasoning/call/usage/done+reason。
- OpenAI Chat：tool_calls 分片、finish_reason、图像转 user 多模态消息。
- Anthropic：thinking 签名 opaque、image block、`cache_control`（system + tools）。
- OpenAI Responses：reasoning item opaque、函数调用、usage。
- `llm.Calls` 按 index 聚合参数；空参数归一 `{}`。
- `llm.Retry` 只在首个事件前重试；`llm.Limited` 提供共享令牌桶与 429 冷却。
- `llm.ConvertSchema` 按方言裁剪工具 schema。

---

## 9. 不变量

1. 事件只追加，投影是纯函数。
2. 每个 tool call 恰好一个结果，任何路径都不留 dangling call。
3. 权限只看契约与结构化目标，不 switch 工具名。
4. 子代理策略在模型可见工具集与执行期 allowlist 双重强制。
5. 取消保留 partial assistant 与已完成工具结果。
6. 压缩有损但可观测：boundary 必须进入事件日志。
7. 后台任务有唯一注册表。
8. fail-closed：无交互端、hook 失败、未知工具、坏 JSON 都不会静默执行。
9. 媒体只存 blob 引用，不把字节写进事件日志。
10. edit/write 对未读或已变化的文件拒绝执行。

---

## 10. 已知边界

- TurnPhase 由 loop 推进，executor 通过 `Request.OnPhase` 回写审批等待与恢复执行；
  LiveState 已镜像相位。
- post-compact 补回最近 3 个完整 Read 的文件内容；更大或 partial 的读取不补。
- 手动压缩有 `Actor.Compact` API，但没有 UI 入口；partial compact 未实现。
- 视频 part 未实现；图像与 PDF 已在三套 adapter 中编码。
- provider-native web search 未接入（默认走 DuckDuckGo HTML）。
- 子代理已登记为 tasks 任务；后台通知与任务输出可能重复展示同一份报告。
- 标题生成、goal continuation、memory 自动提取/dream 尚未接入。

这些是增量扩展点，不影响主循环、工具、权限、压缩和恢复的完整性。
