# Agent 运行时

`internal/agent` 是纯 Go 库，按 [ZCode](https://github.com/zai-org/ZCode) 的 agent 子系统分层：
事件溯源会话、Turn 循环、工具契约与调度、权限协商、上下文分区、压缩、子代理、后台任务、
Hooks、MCP、技能、项目记忆和模型适配。运行时没有 CLI，唯一调用方是桌面应用；
`agent.Runtime` 是 UI 与运行时之间的门面。

依赖方向固定：

```
internal/app ──► internal/agent ──► loop ──► exec / prompt / policy / tool / llm
                                   │
                                   ├── session ──► core / store
                                   └── tools / tasks / hook / change / spill
```

`internal/agent` 不导入 `app`、`mygo`、`database/sql` 或 `base`。持久化、进程、网络和 UI
交互全部通过端口注入，因此整个运行时可以在测试里无头运行。

---

## 1. 包地图

| 包 | 职责 |
| --- | --- |
| `core` | 品牌 ID、消息与 Part、事件词汇与 payload、交互契约、Todo、错误分类 |
| `store` | `EventLog` / `SnapshotStore` / `DraftStore` / `BlobStore` 端口与内存实现 |
| `session` | Actor（唯一事件写入者）、纯函数投影、恢复、订阅、树与叶指针、fork/rewind、文件检查点 |
| `loop` | Turn/Step 循环、prompt 组装、流消费、压缩、输出续写、交互记录 |
| `exec` | 四阶段工具执行：prepare → approve → execute → settle |
| `tool` | `Spec`/`Plan`/`Run` 契约、注册表、冻结工具集、命名、schema 校验与归一、读状态 |
| `tools` | 内置工具：文件、搜索、shell、web、task、todo、plan、ask、skill、memory |
| `tasks` | 后台任务唯一注册表：shell/agent、状态、输出、停止、通知 |
| `policy` | 同步权限矩阵、持久化规则、结构化目标 |
| `policy/shellparse` | POSIX / PowerShell / cmd 解析、只读与写入目标判定 |
| `hook` | 生命周期 Hook runner、用户/工作区/插件来源、工作区信任 |
| `llm` | Provider 契约、流式聚合、停止原因、重试、限流、schema 方言、媒体加载 |
| `llm/openai` | Chat Completions 与 Responses |
| `llm/anthropic` | Messages API、thinking、prompt cache |
| `prompt` | 系统提示、环境/git/日期/上下文分区、历史修复、prune 与摘要压缩 |
| `change` | 预映像、影子快照、回滚验证 |
| `spill` | 超限输出存为 `<data>/agent/artifacts/<session>/<n>.log`，返回 `local://<n>` 引用 |
| `internal/plugin/mcp` | MCP stdio/HTTP 客户端、管理器、工具注册 |
| `runtime_facade.go` | `Runtime.Open`：组装 actor、loop、executor、工具集与恢复 |

---

## 2. 一次 Turn

```
Submit(text, mode, workspace)
  │
  ▼
session.Actor
  ├─ turn.started（默认模型、工具集 digest）
  ├─ loop.Engine.RunTurn
  │    ├─ 环境/git/日期/静态源 → prompt.Assemble
  │    ├─ 预算检查 → prune 或 summary compact
  │    ├─ llm.Provider.Stream（重试只发生在首个事件之前）
  │    ├─ 流式 text/reasoning/tool-call → 完整 assistant message
  │    ├─ 无工具调用：
  │    │    ├─ stop_reason=length → 续写提醒，最多 3 次
  │    │    ├─ Stop hooks → 可要求再跑一轮
  │    │    └─ 完成
  │    └─ 有工具调用：
  │         ├─ exec.prepare：schema 归一/校验 → Plan → PreToolUse → policy
  │         ├─ exec.approve：PermissionRequest hook → 批量审批 → 规则记忆
  │         ├─ exec.execute：按 Access 冲突分波次并行
  │         └─ exec.settle：输出裁剪/artifact → PostToolUse(Failure) → tool.finished
  ├─ turn.ended（status/reason/code/usage/model）
  └─ 投影、快照、订阅推送
```

Turn 相位由 `core.TurnMachine` 推进，合法边集是固定的：
`idle → processing_input → awaiting_model_response → streaming → scheduling_tools →
executing_tools → awaiting_permission / aggregating_results → awaiting_model_response /
completing → idle`。失败进入 `error`。`LiveState` 镜像相位，executor 通过
`Request.OnPhase` 回写审批等待与恢复执行。

---

## 3. 事件、会话树与恢复

事件只追加。`Actor` 是唯一写入者，序号在 actor 内分配；并行工具调用在锁内先预留序号区间与
`Parent`，写入成功后才进入投影，因此不会重号，也不会接到尚未更新的叶子上。

事件族：

| 族 | 事件 |
| --- | --- |
| Session | `created`、`forked`、`model_set`、`mode_set` |
| Branch | `moved`（移动叶指针，不重写历史）、`summary`（被放弃分支的摘要） |
| Turn | `started`、`ended` |
| Message | `user`、`assistant`、`reminder` |
| Tool | `decided`、`started`、`finished`、`activated`（`tool_search` 激活的工具） |
| Interaction | `requested`、`resolved` |
| Compact | `micro`、`boundary` |
| Model | `usage`（压缩、分支摘要等侧调用单独记账） |
| Change | `recorded`、`restored` |
| Subagent | `spawned`、`finished`、`report` |
| Recovery | `applied` |

`session` 的 reducer 是纯函数：同一日志永远得到同一投影。`History` 是模型可见上下文
（boundary + summary + 后续消息），`Messages` 是当前分支的时间线。

日志是追加的树：每条事件带 `Parent`，`Parent == 0` 是会话根。`Navigate(to)` 只追加一条
`branch.moved` 并重放活动路径，被放弃的分支留在日志里可读，但不进入模型上下文与时间线。
投影、恢复和 fork 都只看 root→leaf 的路径。一次性写入整段日志的地方（fork、测试 fixture）
用 `core.Chain` 编号串链。

`Actor.Open` 读取日志；最后一个 turn 缺少 `turn.ended` 时，恢复只看活动路径：

- 为缺少结果的 tool call 合成 `interrupted` 结果；
- 不重复执行已经 `tool.started` 的调用；
- 补写 `turn.ended`，记录 `recovery.applied`；
- 扫描 `subagent.spawned`，恢复未完成的子会话。

持久化失败会把 actor 标记为不可写（fail-closed）；重新打开按日志重放。快照每 500 个事件与
关闭时写入，仅在 `leaf == seq` 时可用。投影版本为 6。

---

## 4. 工具系统

### 契约

```go
type Tool interface {
    Spec() Spec
    Plan(ctx, env, args) (Plan, error)
    Run(ctx, env, call, plan) (Result, error)
}
```

`Spec` 声明最大效果、超时、输出上限、是否 deferred；`Plan` 在执行前声明效果、结构化目标、
`Access` 键和回滚级别，`plan.Effects` 不得超过 `Spec.MaxEffects`。权限层读取契约，不按工具名
分支。

### 工具集与参数

`tool.Resolve` 从注册表解析 allow/deny，分配冲突无关的模型名并冻结 digest。每轮重新解析，
MCP 与插件工具的变化在下一轮生效。`web_fetch`、`web_search`、`skill`、`memory`、全部
`mcp/*` 与 `plugin/*` 工具默认 deferred，由 `tool_search` 按需返回 schema。

`tool.NormalizeArgs` 在 `ValidateSchema` 前运行：`"50"` → `50`、`"yes"` → `true`、单元素数组
解包。schema 校验覆盖 type、required、additionalProperties、enum、const、边界与组合关键字。

### 执行管线

```
allowlist（子代理）
  → NormalizeArgs / ValidateSchema
  → Plan（效果必须在 Spec 内）
  → PreToolUse hooks（可 deny / 改参数，改写后重新校验与 Plan）
  → PermissionRequest hook（allow/deny）
  → policy.Decide（规则 → 模式矩阵 → 边界）
  → ask：批量审批卡；remember 落规则；拒绝/取消补齐结果
  → 带超时执行
  → PostToolUse / PostToolUseFailure hooks（能看到完整输出）
  → 超限输出写入 artifact 并给出 local:// 引用，或裁剪
  → tool.finished（每个 call 恰好一次；Tainted 标记不可信输出）
```

### 内置工具

| 工具 | 关键行为 |
| --- | --- |
| `read` | 默认 2000 行、offset/limit、token 裁剪、空文件/越界提醒、未变更去重、相近文件名、图片 blob、`local://` 引用 |
| `write` | read-before-write、stale 检测、原子写、保持编码/换行、diff |
| `edit` | 8 级匹配（精确/引号/行号前缀/转义/Unicode 转义/trim/缩进/块锚点）、replace_all、stale、diff |
| `apply_patch` | Add/Delete/Update/Move、上下文比对、全量预检后写入 |
| `glob` | `**`、`{a,b}`、按 mtime 排序、100 条上限 |
| `grep` | Windows 走内置 rg 16（首次解包到 `<data>/bin`）：content/files/count、上下文、多行、type、head_limit/offset、大小写、ignore 文件；其它平台或 rg 不可用时回退纯 Go 实现 |
| `shell` | 方言解析、只读目标、timeout、后台任务、进程树终止；捕获上限 8MB，超限由执行层 spill |
| `web_fetch` | http(s)、私网/元数据阻断、重定向逐跳校验、HTML→文本、缓存、大小/类型限制 |
| `web_search` | 查询、域名 allow/block、结果上限；后端为 DuckDuckGo HTML |
| `task` | 前台/后台子代理 |
| `task_output` / `task_stop` | 统一任务注册表的读取与终止 |
| `ask_user` / `submit_plan` | 持久化交互请求与结果 |
| `enter_plan_mode` / `exit_plan_mode` | 会话模式切换；plan 模式隐藏写工具并在策略层拒绝 |
| `todo` / `todo_read` | 完整列表写入、读取、投影与提醒 |
| `skill` | catalog 按需加载、相近名称建议、arguments |
| `memory` | user/project 作用域、write/append/read/list/search/delete、索引重建 |
| `tool_search` | deferred 工具检索；命中的工具写 `tools.activated`，本回合即可调用 |

超限结果存放在 `<data>/agent/artifacts/<session>/<n>.log`，结果文本给出 `local://<n>`。`read` 与
`grep` 能按引用分页读取，`edit`/`apply_patch` 明确拒绝；引用只在同一会话内解析。

---

## 5. 权限

`policy.Decide` 的优先级：

1. 持久化规则（project/session/global，最具体优先）；
2. `DisallowedTools`；
3. `AlwaysAsk`；
4. `AllowedTools`；
5. 模式矩阵。

| 模式 | 只读 | 工作区写 | shell/副作用 | 破坏性 |
| --- | --- | --- | --- | --- |
| `plan` | allow | deny | deny | deny |
| `ask` | allow | ask | ask | ask |
| `autoedit` | allow | allow | ask | ask |
| `auto` | allow | allow | allow | allow |

效果为 0 的工具在 plan 模式下作为控制动作放行（`submit_plan`、`ask_user`、`todo`、
`enter_plan_mode`、`exit_plan_mode`）。

`Access` 决定并行：同 key 且一方写、或任一方 `Exclusive` 则冲突；shell 永远 `Exclusive`。

凭据目录是硬边界：`~/.ssh`、`~/.aws`、`~/.gnupg`、`~/.config/gh`、`~/.docker`、`~/.kube`、
`~/.password-store`、`~/.local/share/keyrings` 在 read/write 的 Plan 目标上直接 Deny，
`auto` 模式与 allow 规则都不能放宽。

不可信数据：文件、命令、web、MCP、插件和子代理报告都标记 `Untrusted`，结果在 prompt
组装时包进 `<untrusted-data source="...">`，内容里的闭合标签会被转义；system prompt 声明
frame 内是数据。存储与 UI 保留原文。

---

## 6. Prompt 与压缩

### 分区

1. 产品/身份前缀（应用提供，缺省用 `prompt.DefaultSystem`）
2. `# Environment`（cwd、是否 git 仓库、platform、shell、OS、下载文件安全提示）
3. `# Model`（ID）
4. desktop 上下文（可选）
5. `# Context management`
6. `untrusted-data` 策略段
7. 静态源（项目指令、memory 索引、skills catalog；每回合取一次）
8. 历史（`Repair` 后；不可信结果在这里包裹）
9. 动态提醒（git 状态、plan mode、上下文占用、剩余步数、todo、待审批、当前日期）

前缀稳定性是硬约束：provider 的 prompt cache 按前缀命中，system 里一个字节变化就会让 tools
与历史重新计费。`# Environment`、`# Model` 与静态源只放会话内稳定的事实；git 分支、
clean/dirty、最近提交和日期放在历史之后的动态块。

`prompt.Repair` 保证每个 tool call 恰好一个 result，删除 orphan result。

### 压缩

- **计量**：优先用 provider 上次报告的 input+output 作为锚点，再估算新增内容；没有锚点才回退
  全文估算。图片/文件固定按 1600 token 计。压缩点 =
  `min(配置比例 × 窗口, 85% × (窗口 - 输出预留))`，输出预留至少 8k、最多窗口的 1/4。
- **prune**（压缩点的 70%）：就地抹除旧的成功工具结果，占位符为
  `[old tool output omitted: name (N bytes, M parts)]`。三道闸门：结果本身小于 50 token 不抹；
  `skill` 结果、`skill://` 与受保护路径不抹；候选之后的上下文超过 8k token 不抹（改写会触发
  前缀缓存重建，省下的 token 不够付 cache miss）。错误结果永不抹。两类免费抹除：被更新读取
  取代的旧 `read`，以及工具声明 `Useless` 的结果。
- **summary compact**：按 token 预算保留最近约 20k 的完整消息（至少最后一个 model turn），
  摘要携带用户原话（最新 8 条，单条 4KB 截断）、动过/读过的文件（最新 60，跨多次压缩合并）
  与结构化摘要（Goal、Constraints、Progress、Decisions、Files、Commands、Next steps）。
  History 渲染为 `<conversation-summary>` + `<earlier-user-messages>` + `<files-modified>` +
  `<files-read>`。
- **cached / condensed**：默认把摘要指令追加到当前 history 末尾，复用同一份
  system+tools+history 前缀；历史大到放不下摘要请求时，改用裁剪过的纯文本 transcript
  （budget = `min(压缩点 × 0.6, 120k)`），overflow 后按被拒大小的一半再缩。
- **reactive**：provider 报 context overflow 时强制 condensed 压缩并重试该模型步，最多 2 次。
- **回补**：压缩后把被丢弃的最近完整 `read` 内容以 reminder 回补，最多 3 个文件、合计 32KB。

压缩切点不拆 tool 单元：一个 call 与它的结果永远落在同一侧。boundary 精确落在最后一条
被摘要的消息上，并写入事件日志。

---

## 7. 子代理与后台任务

- `tools/task` 通过 `tool.Spawner` 创建子会话；前台等待报告，后台立即返回。
- 应用侧 spawner 应用子代理定义的 system prompt、模型角色、模式、步数和工具过滤；子代理模式
  与父模式取交集，禁止递归 spawn。全进程最多 4 个子代理同时运行，其余排队。
- 后台报告写 `subagent.report` 事件（child/agent/status/report/footer/usage），投影把报告渲染
  为 tainted system 消息并进入 History；headless 父线程自动起一轮处理报告，交互式线程只展示。
- 报告 footer 含 agent 名、状态、in/out token 和 child id；子代理 usage 记在子会话，
  不并入父轮次。
- `output_schema` 可选：要求子代理最终消息是单个 JSON 值，应用校验失败时在报告后追加说明。
- 子代理步数耗尽或同一失败调用达到第 4 次时，进入无工具的最终报告步；交互线程在同样条件下结束本轮。
- `tasks.Registry` 是后台工作的唯一运维事实源：Create/Attach/Finish/Progress/Stop/List/Output，
  输出写 `<dir>/<task>.log`，通知格式为 `<task-notification>`。
- 后台 shell 使用独立进程组；停止时 Windows 用 `taskkill /T`，POSIX 向进程组发信号。

---

## 8. Hooks

事件：`SessionStart`、`SessionEnd`、`SubagentStart`、`SubagentStop`、`UserPromptSubmit`、
`PreToolUse`、`PostToolUse`、`PostToolUseFailure`、`PermissionRequest`、`PreCompact`、
`PostCompact`、`Stop`。

- 每个 hook 独立超时，总预算 30s；PreToolUse 失败按来源升级为 ask/deny。
- 只有用户 hook 可以 Allow；Ask/Deny 永远取更严格者。
- PreToolUse 可以改写参数；Post 系列失败只记录。
- 工作区 hook 受信任门控；连续失败 5 次自动停用。

---

## 9. 模型层

- `llm.Provider` 统一 `Stream`，Chunk 包含 text/reasoning/call/usage/done+reason。
- OpenAI Chat：tool_calls 分片、finish_reason、图像转多模态消息。
- Anthropic：thinking 签名以 opaque 保存、image/document block、`cache_control`（system + tools）。
- OpenAI Responses：reasoning item 以 opaque 保存、函数调用、usage。
- `llm.Calls` 按 index 聚合参数；空参数归一为 `{}`。
- `llm.Retry` 只在首个事件前重试；`llm.Limited` 提供共享令牌桶与 429 冷却。
- `llm.ConvertSchema` 按方言裁剪工具 schema；不可表达的工具被剔除并通过 `Deps.Diagnostic` 报告。
- opaque 数据只回传给同族且兼容的模型；模型只在 Turn 边界切换。

---

## 10. 不变量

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
11. 会话前缀字节稳定：易变事实只在历史之后的动态块。
12. 工具输出不静默丢失：超限结果存为可寻址 artifact，read/grep 能分页读取。
13. 不可信输出只作为证据：prompt 里的 `<untrusted-data>` frame，存储与 UI 保留原文。
14. 压缩边界精确落在最后一条被摘要的消息上；保留段仍在 History。
15. 压缩切点不拆 tool 单元。
16. 削掉的上下文可寻回：prune 只改模型看到的历史，事件日志保留原文。
17. 日志是树、投影走路径：`Parent == 0` 是根；移动叶指针不重写、不删除历史。
18. 序号与 `Parent` 在写之前预留；写失败 fail-closed。

未实现项与已测量范围见 [STATUS.md](STATUS.md)。
