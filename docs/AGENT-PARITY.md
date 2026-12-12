# Agent 填充施工计划（对照 ZCode）

本文是自研 agent 的施工进度与验收清单。目标是按
[ZCode](https://github.com/zai-org/ZCode) 的 agent 子系统逐模块填充
`internal/agent`，不是只让循环跑通。

- 参照源码：`D:\zcode-src`（`apps/zcode-cli/packages/core/src`，约 10 万行）
- 本仓库：`internal/agent`（本轮开始前 85 个 Go 文件、17,244 行；本轮后约 23,500 行）
- 架构约束：`internal/agent` 不导入 `internal/app`、`mygo`、SQLite；所有 IO 走端口。
- 验收：每个包有单元测试；`go test ./internal/agent/...`、`go vet`、架构检查通过。

## 1. 当前架构

```
internal/agent
├── core        事件、消息、投影、Turn 相位、调度器
├── session     Actor（唯一写入者）、恢复、快照、订阅、fork/rewind
├── loop        Turn/Step 循环、prompt 组装、压缩接线、交互记录
├── exec        四阶段执行：prepare → approve → execute → settle
├── tool        工具契约、注册表、命名、schema 校验、读状态
├── tools       内置工具（文件、搜索、shell、web、task、todo、plan、ask、skill、memory）
├── policy      同步策略、规则、结构化目标
├── policy/shellparse  POSIX/PowerShell/cmd 解析与只读判定
├── hook        Hook 事件、命令执行、工作区信任
├── llm         Provider 契约、流式聚合、重试、限流、schema 方言
├── llm/openai  Chat Completions 与 Responses
├── llm/anthropic  Messages
├── prompt      系统提示组装、历史修复、token 估算、micro/summary compact
├── change      预映像、快照、回滚
├── store       事件日志、快照、草稿、blob 端口
└── runtime_facade.go  Engine 门面
```

## 2. ZCode → Veylo 模块对照

| ZCode | Veylo | 状态 |
| --- | --- | --- |
| `core/src/agent/turn-state.ts` + `turn-machine.ts` | `core`（TurnPhase/状态机） | 已有，需要把每个流/工具阶段都推进 |
| `core/src/runtime/methods/turn*.ts` | `loop/loop.go` | 已有主循环，缺输出续写、流恢复、预算提醒 |
| `core/src/runtime/methods/compact*.ts` | `prompt.Compact` + `loop.compactIfNeeded` | 有 micro/summary/boundary，缺 partial、session-memory、post-compact 恢复 |
| `core/src/context/*` | `prompt` + app 的 `agentSystemPrompt` | 只有静态块，缺 environment/date/desktop/instructions 分层与 cache hint |
| `core/src/tool/handlers/read.ts` | `tools/fs.go` read | 基础版，缺媒体、PDF、去重、相近文件名、token 上限 |
| `core/src/tool/handlers/write.ts` | `tools/fs.go` write | 基础版，缺 read-before-write、原子写、diff、编码/换行保持 |
| `core/src/tool/handlers/edit.ts` + `edit-matchers.ts` | `tools/fs.go` edit | 基础版，缺 8 级匹配、replace_all、stale 检测、diff |
| `core/src/tool/handlers/apply-patch.ts` + `patch-parser.ts` | — | **缺失** |
| `core/src/tool/handlers/glob.ts` | `tools/search.go` glob | 基础版，缺按 mtime 排序、截断提示、隐藏目录策略 |
| `core/src/tool/handlers/grep.ts` | `tools/search.go` grep | 基础版，缺 output_mode/context/multiline/type/head_limit |
| `core/src/tool/handlers/bash.ts` | `tools/shell.go` | 基础版，缺后台任务、超时参数、长输出落盘、终止 |
| `core/src/tool/handlers/webfetch*.ts` | `tools/web.go` | 基础版，缺 HTML→文本、缓存、私网 egress guard、重定向策略 |
| `core/src/tool/handlers/websearch*.ts` | — | **缺失** |
| `core/src/tool/handlers/task-output.ts` / `task-stop.ts` | 仅 task 工具 | **缺 task_output / task_stop** |
| `core/src/tool/handlers/todo.ts` | `tools/todo.go` | 只有写，缺 todo_read |
| `core/src/tool/handlers/plan-mode.ts` | `tools/plan.go` | 只有 submit_plan，缺 enter/exit plan mode |
| `core/src/tool/handlers/skill.ts` | `tools/skill.go` | 已有加载；缺相近名称建议、参数传递 |
| `core/src/tool/handlers/tool-search.ts` | `tools/toolsearch.go` | 已有；需要检索评分与 deferred 状态 |
| `core/src/tool/handlers/agent.ts` | `tools/task.go` + app `spawn.go` | 前台/后台子代理，报告登记到 tasks |
| `core/src/subagent/*` | app 子代理定义 + `tools/task.go` | 内置 Explore/Plan/general-purpose、工具池过滤、模式收紧、后台通知 |
| `core/src/memory/*` | `tools/memory.go` + integrations | 索引、读写/追加/删除、检索、作用域隔离；缺自动提取与 dream |
| `core/src/hooks/*` | `hook` | Runner/信任 + 全部生命周期事件 |
| `core/src/mcp/*` | `internal/plugin/mcp`（客户端/管理器）+ 注册表 | 已实现；MCP 工具以 registry 条目进入 agent |
| `core/src/permission/*` | `policy` + `exec.approve` | 已有矩阵/规则/broker |
| `core/src/system-reminder/*` | `loop.dynamicReminders` | 基础版 |
| `core/src/agent/message-history.ts` | `prompt.Repair` + actor History | 已有 orphan 修复 |

## 3. 阶段与验收

### P-A 工具内容填充 — 完成

| # | 交付 | 状态 / 验收 |
| --- | --- | --- |
| A1 | 文本基础：UTF-8/UTF-8 BOM/UTF-16/GB18030、CRLF、二进制、大小/行数/token 估算 | 完成；`text.go`，覆盖于 `parity_test.go` |
| A2 | Read：offset/limit、默认 2000 行、空文件/越界提醒、未变更去重、相近文件名、图片 blob | 完成；`TestReadWindowAndUnchangedStub`、`TestReadEmptyMissingAndBinary`、`TestReadImageStoresBlobAndReturnsPart` |
| A3 | Write：read-before-write、stale 拒绝、原子写、编码/换行保持、diff | 完成；`TestWriteRequiresReadAndPreservesLineEndings` |
| A4 | Edit：8 级匹配、replace_all、同文拒绝、stale、引号风格、diff | 完成；`TestEditFuzzyAndReplaceAll`、`TestEditDetectsStaleFile` |
| A5 | ApplyPatch：Add/Delete/Update/Move、上下文比对、全量预检 | 完成；`TestApplyPatchAddUpdateMoveDelete`、`TestApplyPatchVerifiesBeforeWriting` |
| A6 | Glob/Grep：mtime 排序、100 条上限、output_mode、context、multiline、type、head_limit | 完成；`TestGrepModesAndContext`、`TestGlobBraceAndLimit`；Windows 主路径走内置 rg 16（`search_rg_windows_test.go`），Go 实现保留为回退 |
| A7 | Shell：timeout、后台任务、进程树终止、输出上限、只读判定 | 完成；`TestShellBackgroundAndTaskOutput`、`TestShellForegroundExitCode` |
| A8 | WebFetch/WebSearch：HTML→文本、私网/元数据阻断、重定向校验、缓存、搜索过滤 | 完成；`TestFetch*`、`web_test.go` 内部用例 |
| A9 | TodoRead、Enter/ExitPlanMode、TaskOutput、TaskStop | 完成；`TestTodoReadAndPlanModeTools`、`TestTaskStop` |

### P-B 上下文与提示词 — 完成

- `prompt.EnvInfo` + `DetectEnvironment`：cwd/platform/shell/model/git 分支。
- environment、model、gitStatus、desktop、context-management、current-date 分区。
- app 的 `agentEnvironment` 每回合读取一次 git 状态（3s 上限），子代理同样注入。
- 动态提醒：plan mode、上下文占用、剩余步数、todo、待审批。
- `prompt.DefaultSystem` 让 agent 库在没有产品提示时也能运行。

### P-C 主循环 — 完成（核心行为）

- 输出 token 续写：`stop_reason=length/max_tokens` 自动续写，最多 3 次。
- 工具重复调用提醒、空响应拒绝、流中断保留 partial、reactive compact。
- 每轮重新解析工具集、deferred 工具检索、交互事件持久化、fail-closed 审批。
- `core.TurnMachine`：合法相位迁移、`LiveState.Phase` 实时镜像，loop 在模型请求、
  流式、调度、执行、聚合、完成/失败处推进。

### P-D 压缩与会话 — 基本完成

- microcompact：保留最近 N 条成功结果，错误结果不压缩，摘要含工具名/字节数。
- summary：结构化摘要提示词、`<analysis>/<summary>` 清洗、失败重试 3 次并缩小 keep。
- boundary 进入事件日志；PostCompact hook。
- `Actor.Compact` 手动压缩入口（turn 运行中拒绝），runner 通过可选 `Compactor` 接口执行。
- Read 的 display 持久化 hash/size/mtime/offset/partial，resume 后 `hydrateReadStates`
  重建 read-before-edit；文件已变化时仍走 stale 错误。
- post-compact 自动补回最近 3 个完整 Read 的文件内容（32KB 上限，partial 不补）。
- 剩余：partial compact、session-memory compact。

### P-E 子代理与后台任务 — 完成

- `internal/agent/tasks` 统一注册表（shell/agent/workflow），状态、停止、输出、通知。
- Bash `run_in_background`、TaskOutput（block/timeout）、TaskStop（进程树）。
- 子代理前台/后台、模式收紧、工具池过滤、SessionStart/Stop → SubagentStart/Stop。
- app 全进程共享一个 tasks 注册表；子代理记录为 `agent` 任务，报告写入任务输出，
  TaskStop 可取消子代理。

### P-F MCP / Skills / Memory / Hooks — 完成

- MCP：`internal/plugin/mcp` 的 stdio/HTTP 客户端与管理器把工具注册进同一 registry。
- Skills：catalog、按需加载、相近名称建议、`arguments` 注入。
- Memory：write/append/read/list/search/delete，索引重建，作用域隔离。
- Hooks：Session/Subagent/UserPrompt/PreToolUse/PostToolUse/Failure/PermissionRequest/
  PreCompact/PostCompact/Stop，全部可拒绝、改写参数、注入上下文。

### P-G 模型层 — 完成

- OpenAI Chat、Anthropic Messages、OpenAI Responses 流式适配。
- finish reason、usage、reasoning/opaque、重试、限流、schema 方言。
- Anthropic prompt cache（system + tools 的 `cache_control`）。
- 图像与 PDF part 的 blob → base64：Anthropic image/document block，OpenAI Chat 图像
  转多模态消息、PDF 文本占位，Responses input_image/input_file。
- 剩余：视频 part、provider-native web search。

### P-H 验证 — 完成

- `go test ./...`、`go vet ./...` 通过。
- Golden trajectory 与 crash injection 通过。
- agent 仍不导入 app/mygo；新增 `tasks` 包只依赖 core/kit。

### P-I 上下文经济学与证据边界 — 完成

对照 `egoist/oi` 的增量改造；不替换 ZCode 的事件词汇与主循环语义，只细化实现。

| # | 交付 | 验收 |
| --- | --- | --- |
| I1 | 前缀稳定：gitStatus/日期移到 history 之后的动态块；Source/Skills 每回合取一次 | `TestEnvironmentSections`、agentbench `prompt.sections` |
| I2 | anchored 计量、输出预留压缩点、micro 按压缩点比例 | `TestEstimateAnchoredUsesReportedUsage`、`TestCompactionLimits` |
| I3 | 压缩 token 预算、用户原话/文件清单 carry、cached/condensed 摘要、精确 boundary | `TestCompactCarriesUsersAndFiles`、`TestCompactFallsBackToCondensed`、`compaction.*` |
| I4 | 大输出 spill 到 `<data>/tool-output`，8MB 捕获上限，模型可 read/grep 翻页 | `TestWriteSavesWholeOutputAndNamesIt`、`TestOutputBudgetSpillsToReadableFile` |
| I5 | taint frame + 凭据目录硬拒绝 | `TestUntrustedResultsAreFramed`、`TestSensitivePathDeniedEvenInAuto` |
| I6 | 空回 nudge、截断不执行、卡死 4 次、子代理报告步、pause/refusal | loop 新增用例 |
| I7 | tiered 工具面（web/skill/memory/MCP/插件默认 deferred）+ `tools.activated` | `TestFilterToolsTiersTheSurface`、`TestToolsActivatedIsRecorded` |
| I8 | 子代理报告事件、footer/usage、`output_schema`、4 并发上限 | projection/recover/spawn 用例 |

### P-J 证据寻址与压缩经济学（对照 oh-my-pi，M1）— 完成

只取 OMP 的经营手段，不换 ZCode 的事件词汇：证据可寻址、压缩先花"零 token"、
削掉的东西永远能找回。

| # | 交付 | 验收 |
| --- | --- | --- |
| J1 | artifact 寻址：超限输出存为 `<data>/artifacts/<session>/<n>.log` 并给出 `local://<n>`，结果不再暴露绝对路径；id 跨重启只增不减、并发独占领取 | `spill.TestWriteSavesWholeOutputAndNamesIt`、`TestIDsMoveForwardAcrossRestarts`、`TestConcurrentPutsGetDistinctIDs` |
| J2 | read/grep 解析 `local://`（目标写作 `TargetResource`，不触发"工作区之外"审批）；edit/apply_patch 明确拒绝；引用只在本会话内可解析 | `tools.TestReadAndGrepStoredArtifact`、`TestArtifactRefsAreSessionScoped` |
| J3 | 压缩切点不拆 tool 单元：call 与它的结果永远同侧，`Repair` 不再需要删孤儿结果 | `prompt.TestNormalizeCutKeepsToolUnits`、`TestCompactNeverSplitsAToolExchange` |
| J4 | `Prune` 替代按条数的 microcompact：50 token 保底、`skill` 与受保护路径、8k 后缀 cache 闸门、superseded read、工具声明的 `Useless` 结果 | `prompt.TestPruneBlanksOldEvidence`、`TestPruneNeverBlanksProtectedOrTinyEvidence`、`TestPruneSupersedesReadsAndElidesUseless` |
| J5 | 账本：`compact.boundary.tokens_after`、`compact.micro.saved_tokens`、`model.usage` 侧调用事件；conversation 把它以 `side:<seq>` 键并入用量记录，压缩成本不再丢失 | agentbench `compaction.*`、`loop.TestManualCompactWritesBoundary` |

非目标（本轮不做，见 M2/M3/M4）：会话树、hashline 编辑锚点、按目标授信、子代理复活。

### P-K 会话树（对照 oh-my-pi，M2 第一步）— 完成

只做数据与投影：追加日志加 `Parent`、叶指针、导航与按路径 fork；UI 与分支摘要
留到下一步（没有 UI 入口前不暴露死 API）。

| # | 交付 | 验收 |
| --- | --- | --- |
| K1 | 事件信封加 `Parent`（0 = 根）；fork 与 fixture 用 `core.Chain` 一次性编号串链 | `session.TestChainedLogReadsAsOneChain`、`TestPathToFollowsParents` |
| K2 | Actor 追加时把首条接到叶子、其余串成链；`Projection.Leaf` 暴露当前位置 | `TestNavigateSplitsTheTranscript` |
| K3 | `Navigate(to)` 只追加一条 `branch.moved` 并重放活动路径，历史不删 | 同上（被放弃的分支仍在日志里） |
| K4 | 打开会话：快照只在 `leaf == seq` 时可用，否则整条日志重放；恢复只看活动路径 | `TestReopenKeepsTheBranch` |
| K5 | `Fork(at)` 复制以 `at` 结尾的路径（而不是文件前缀），复制后父子按 0 规则重建 | `TestForkCopiesTheActiveBranch` |
| K6 | `session_events` 的 `parent` 列直接写进基础 schema，投影版本升到 6 | 建表语句 + 快照导入导出 |
| K7 | 移动时可让 summarizer 概括被放弃的分支，写成 `branch.summary` 挂在目标之后；摘要失败则取消移动；用量记 `model.usage{branch-summary}` | `TestNavigateSummarizesTheAbandonedBranch`、`TestNavigateSummaryFailureKeepsTheBranch` |

非目标（下一步）：时间线 UI 入口。`conv.message.action` 目前只声明、不渲染
（`view.go` 的 `messageActions` 循环体是空的），所以"从此处继续"要先补动作渲染。

## 4. 进度日志

### 2026-12-09

- 建立本清单，盘点 ZCode 与 Veylo 的模块差距。
- P-A 完成：文本/编码基础、Read/Write/Edit/ApplyPatch、Glob/Grep、Shell 后台、
  WebFetch/WebSearch、TodoRead、PlanMode、TaskOutput/TaskStop；新增 `tasks` 注册表。
- P-B 完成：环境/git/日期/上下文管理分区，plan/context/step 提醒。
- P-C：输出 token 续写、多次压缩重试、重复调用提醒。
- P-D：microcompact 保留错误与命名摘要，结构化摘要提示词。
- P-E：后台任务统一注册表与进程树终止。
- P-F：Hooks 全事件；Skills 建议/参数；Memory 检索/追加/删除。
- P-G：finish reason、Anthropic prompt cache、图像/PDF blob 与三套 adapter 编码。
- P-C：`core.TurnMachine` 与 `LiveState.Phase`，executor 回写审批相位。
- P-D：`Actor.Compact` 手动压缩；Read display 持久化读元数据，resume 后水合 ReadState。
- P-E：app 全进程共享 tasks 注册表，子代理登记为 agent 任务并可被 TaskStop 取消。
- 全仓测试、vet、archcheck -strict 通过；golden 已按新工具集与 Write 文案更新。

### 2026-12-11

- P-I 完成（对照 egoist/oi）：
  - 上下文前缀稳定：`EnvInfo.Sections` 只留稳定块，`EnvInfo.Dynamic` 承载 git；静态源
    与 skills 每回合取一次。`prompt.UntrustedPolicy` 是固定段落。
  - 计量：`prompt.EstimateAnchored`、`CompactionLimit`、`DecideLimits`；usage 统一为
    “InputTokens 含 cache”，Anthropic adapter 归一，cost 先扣 cache。
  - 压缩：`prompt.Compact` 按 token 预算选切点、carry 用户原话与文件清单、cached 与
    condensed 两种摘要请求；`HistorySeqs` 让 boundary 精确落在最后被摘要的消息；
    ProjectionVersion 5。
  - 输出：`internal/agent/spill`；exec 在 PostToolUse 之后 spill，shell 捕获上限 8MB。
  - 证据边界：`Spec.Untrusted` → `ToolResult.Tainted` → prompt frame；凭据目录硬拒绝。
  - 回合韧性：空回 nudge、截断不执行、失败计数（2 警告/4 停止）、步数预算提醒、
    子代理无工具报告步、pause_turn/refusal。
  - 工具面：tiered deferred；`tools.activated` 事件。
  - 子代理：`subagent.report` 事件、footer、usage、`output_schema`、全进程 4 并发。
- 全仓 `go test ./...`、`go vet ./...`、`archcheck -strict`、agentbench 通过。

### 后续（不影响主循环）

1. 手动压缩的 UI 入口（`Actor.Compact` API 已有）；partial compact。
2. Memory 自动提取/合并（dream）与来源标记。
3. 标题生成 sidecar 与 goal continuation（需要产品入口）。
4. 视频 part 与 provider-native web search。
