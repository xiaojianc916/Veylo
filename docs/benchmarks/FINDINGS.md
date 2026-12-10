# 基准测试发现与修复记录（2026-12-10）

`REPORT.md` 是机器生成的数据。本文记录首轮基准发现的 8 个缺陷、根因、修复方式，
以及修复后的验证结果。

**当前状态：87/87 能力用例通过，29/29 性能基准在预算内。**

| # | 级别 | 缺陷 | 用例 | 状态 |
| --- | --- | --- | --- | --- |
| 1 | P0 | 畸形工具参数导致回合 goroutine panic | `stream.malformed-tool-args` | 已修复 |
| 2 | P0 | Plan 模式拒绝控制类工具，且无法退出 | `permissions.plan-control-tools`、`permissions.enter-exit-plan` | 已修复 |
| 3 | P1 | 会话切换模型不生效 | `session.model-switch` | 已修复 |
| 4 | P1 | 用户拒绝的原因不进入模型上下文 | `permissions.denial-explained` | 已修复 |
| 5 | P1 | 快照丢失 Read display，重启后读状态失效 | `session.read-hydration` | 已修复 |
| 6 | P1 | 压缩后 Read 回补函数从未调用 | `compaction.read-restore` | 已修复 |
| 7 | P2 | 未声明 schema 方言时 deferred 不生效 | `prompt.deferral-default-dialect` | 已修复 |

## 修复明细

### 1. 畸形工具参数 panic（P0）

- 根因：流式参数由模型分片拼成，`loop/loop.go` 直接把未校验的 `json.RawMessage`
  写进 assistant 事件；`loop.must` 在 `json.Marshal` 失败时 panic。
- 修复：聚合完成后先 `json.Valid`，无效参数归一为 `{}`。工具随后被 schema 校验
  拒绝，模型收到 “Invalid arguments”，回合继续，调用仍留在历史里。
- 验证：用例在子进程运行，确保崩溃不会再带走整个测试二进制。
- 文件：`internal/agent/loop/loop.go`

### 2. Plan 模式拒绝控制工具（P0）

- 根因：`policy/policy.go` 的 plan 分支只放行只读效果；`submit_plan`、`ask_user`、
  `todo`、`exit_plan_mode` 的计划效果为 0，全部被 Deny。`exit_plan_mode` 因此永远
  无法执行，plan 模式无法通过工具闭环退出。
- 修复：plan 模式下，`Plan.Effects == 0` 的计划视为控制动作放行。这是契约判断：
  效果为 0 的工具按约定不能产生副作用，而不是按工具名开白名单。
- 验证：`permissions.plan-control-tools` 覆盖 submit_plan / ask_user / todo /
  exit_plan_mode；`permissions.enter-exit-plan` 覆盖“进入 → 拒绝写 → 退出 → 写”。
- 文件：`internal/agent/policy/policy.go`

### 3. 切换模型不生效（P1）

- 根因：`session/actor.go:startTurn` 解析出会话模型，但只写进 `turn.started`
  事件；传给 runner 的 `TurnInput` 没有模型，loop 回落到运行时默认模型。
- 修复：解析后把 `in.Model` 与 `in.Mode` 写回 `TurnInput`。顺带修复了同一处的
  模式传播：未显式传 `Mode` 时，会话存储的模式现在真正进入本回合。
- 验证：`session.model-switch` 断言 provider 收到的 `Request.Model`；新增
  `session.mode-persist` 断言未传 Mode 时写入按会话的 auto 模式执行。
- 文件：`internal/agent/session/actor.go`

### 4. 拒绝原因不进入模型上下文（P1）

- 根因：`exec/exec.go` 对 `denied` 状态不写 `tool.finished` 的 result；模型只看到
  `prompt.Repair` 合成的 “No result was recorded for this call.”。
- 修复：拒绝也写入 `ErrorResult`（“Denied by the user: …” 等）。`Status` 仍区分
  denied/error，UI 语义不变，但模型能据此换策略。
- 验证：`permissions.denial-explained` 检查下一次请求中的 tool result 文本。
- 文件：`internal/agent/exec/exec.go`

### 5. 重启后 Read 状态失效（P1）

- 根因一：快照的 `toolResult` 没有 `Display`，关闭会话保存的快照丢掉 Read 的
  hash/size/mtime，`hydrateReadStates` 读不到读记录。
- 根因二：水合后的 mtime 只有毫秒精度，原比较用纳秒，亚毫秒 mtime 会被误判为
  “文件已修改”。
- 修复：快照持久化 `Display` 并提升 `ProjectionVersion` 3 → 4（旧快照自动丢弃并
  从日志重放）；stale 判断的 mtime 比较统一到毫秒，内容仍以 digest 为准。
- 验证：`session.read-hydration`：读文件 → 关闭重开 → 不重读直接编辑。
- 文件：`session/actor_snapshot.go`、`session/actor_projection.go`、`tools/fs.go`

### 6. 压缩后 Read 回补未接线（P1）

- 根因：`loop/loop.go` 的 `restoredReadFiles` 有实现、有 32 KiB 上限，但全仓库没有
  调用点。
- 修复：summary 压缩写入 boundary 后调用它，并把回补内容作为 reminder 事件写在
  boundary 之后（后续步骤从投影重读历史时仍然可见）；手动 `Engine.Compact` 同样
  回补。
- 验证：`compaction.read-restore` 在压缩后的请求里断言恢复块与文件内容。
- 文件：`internal/agent/loop/loop.go`

### 7. 未声明方言时不 deferred（P2）

- 根因：`runtime_facade.go:filterTools` 在 `dialect == ""` 时提前返回，40 个工具的
  阈值在其后，永远不会执行。
- 修复：方言过滤与数量阈值解耦；无方言时仍按数量把非核心工具标记为 deferred。
  同时保留“少量工具直接复用冻结集合”的零分配快路径。
- 验证：`prompt.deferral-default-dialect` 用默认方言 + 45 个插件工具断言
  “Tools available on request” 与 `tool_search`。
- 文件：`internal/agent/runtime_facade.go`

## 性能观察（全部在预算内）

测量方法：每个基准取 3 次运行的中位数；回合结束由 actor 订阅信号通知，不含轮询睡眠。

- **权限决策 1.23 ms/次**：`policy.Decide` 对每个 path target 调
  `resolvePath` → `filepath.EvalSymlinks`，每次都走文件系统。CPU profile 显示
  96% 时间在 `stat`/`GetFileAttributesEx`。它比一个完整空回合（0.18 ms）贵约 7 倍，
  是每次工具调用的固定税，也是 8 并行工具批次（11.6 ms ≈ 8 次串行判断）的主要成本。
- **读取 1 MB 文本 56.8 ms、43 MB 分配、718k 次分配**：`readLineWindow` 与逐行
  格式化对 1 MB 输入产生约 43 倍临时分配；大文件读取是当前最重的工具路径。
- **前台 shell 364 ms（Windows）**：成本主要是 PowerShell 启动，不是 harness。
- 其余：空回合 0.18 ms、单工具回合 1.32 ms、四步工具回合 7.0 ms、
  8 并行工具 11.6 ms、8 会话并发 1.06 ms/批、1000 条历史 prompt 组装 0.27 ms、
  1000 轮会话打开 8.7 ms、事件追加 2.6 µs。

## 后续可做（非阻塞）

1. 缓存 policy 的工作区根解析，减少每工具调用的文件系统开销。
2. 优化大文件 Read 的分配（行索引/流式格式化）。
3. shell 优先直接执行，避免解释器启动税。

重跑验证：

```bash
go run ./scripts/agentbench
go test ./internal/agent/... -count=1
```
