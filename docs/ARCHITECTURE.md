# 架构

Veylo 是单进程 Go 桌面应用：一个窗口、一个 SQLite 数据库、一个二进制。界面由 MyGo Native UI
直接绘制，业务按功能切片放在 `internal/features`，组合根在 `internal/app` 手写装配。

`go run ./scripts/archcheck -strict` 守护依赖方向。检查按层校验导入、`init`、包级变量、
`ui.*` 令牌字面量和文案前缀；任何违规都会失败，没有基线豁免。

---

## 1. 依赖层次

| 层 | 包 | 允许依赖 |
| --- | --- | --- |
| 入口 | `cmd/veylo` | `internal/app` |
| 组合根 | `internal/app` | 全部内部包 |
| 功能切片 | `internal/features/<name>` | 本切片、`contract`、`agent`、`plugin/{host,manifest,mcp,grant}`、`workbench`、`ui`、`base`、`locales`、`kit`、MyGo |
| 插件界面 | `internal/plugin/view` | `plugin`、`workbench`、`ui`、`base`、`contract`、`locales`、`kit`、`sdk`、MyGo |
| 插件宿主 | `internal/plugin` | `agent`、`base`、`contract`、`kit`、`sdk`；`wazero` 只允许 `plugin/wasm` |
| 外壳 | `internal/workbench` | `ui`、`base`、`contract`、`locales`、`kit`、`workbench`、MyGo |
| 设计系统 | `internal/ui` | `ui`、`kit`、`contract`、`locales`、MyGo 的 `ui`/`style`/`i18n` |
| Agent | `internal/agent` | `agent`、`kit`、`contract` |
| 基础服务 | `internal/base` | `kit`、`base`、`modernc.org/sqlite`；`base/proc` 可用 `x/sys`；`base/proc` 与 `base/secret` 可用 MyGo |
| 契约 | `internal/contract` | `kit` |
| 文案 | `internal/locales` | MyGo 的 `i18n` 与语言包 |
| 工具 | `internal/kit` | `kit` 自身 |

三条硬约束：

- 功能切片之间不互相导入。跨切片共享的类型、事件与接口由 `internal/contract` 承载，
  只有出现第二个消费方或要暴露给插件时才进入该层。
- `internal/agent` 不导入 `app`、`mygo`、`database/sql` 或 `base`，可在无头测试中直接运行；
  持久化、进程、网络与交互全部通过端口注入。
- 插件宿主输出数据与快照，界面适配集中在 `plugin/view`，插件代码不会运行在 UI 线程上。

---

## 2. 包职责

| 包 | 职责 |
| --- | --- |
| `cmd/veylo` | 启动、单实例锁、数据目录、日志、版本注入、信号退出 |
| `internal/app` | 组合根：窗口与外壳装配、路由、菜单、命令、快捷键、设置桥接、按功能持有视图状态 |
| `internal/features/conversation` | 线程、事件日志、快照、草稿、权限规则、提交与中断恢复、交互应答、时间线视图 |
| `internal/features/models` | 模型配置与角色、能力与定价、凭据引用、供应商工厂、模型选择器与设置页 |
| `internal/features/usage` | 每轮用量记录、事件回填、用量页与今日徽标 |
| `internal/features/preferences` | 设置声明与生成页、外观、关于、agent/记忆/个性化/能力/存储页面 |
| `internal/features/workspace` | 工作区信任、文件树与预览、Git 状态与 diff、命令运行器、文件/审查/终端面板 |
| `internal/features/automation` | 间隔与每日任务、调度器、任务编辑器、无头启动线程 |
| `internal/features/integrations` | 插件管理、MCP 服务器、技能发现、子代理定义与对应设置页 |
| `internal/contract` | 线程、工作区、模型、用量契约与插槽表 |
| `internal/ui` | 三层令牌、主题解析与作用域、组件、模式、图标、画廊、运行时 UI 断言 |
| `internal/workbench` | 外壳、路由、插槽注册表、命令注册表、帧合并调度器、dock、设置页生成器、模块契约 |
| `internal/plugin` | 清单校验、授权存储、wazero 运行时、宿主函数、MCP 客户端、声明式面板渲染 |
| `internal/bundled/workbuddy` | WorkBuddy 反向代理：账号、轮换、本地端点、模型注册、设置页 |
| `internal/agent` | agent 运行时，见 [AGENT.md](AGENT.md) |
| `internal/base` | 数据库、blob、总线、设置、凭据、进程、日志、数据目录 |
| `internal/kit` | ID、错误分类、时钟、同步、文件、JSON 等最小工具 |
| `internal/locales` | 生成的文案目录与覆盖检查 |
| `sdk/` | 插件 ABI（`api`）、面板 schema（`uischema`）、Go PDK（`pdk`）、Rust PDK（`rust`） |
| `examples/plugins` | 四个可运行示例：`example.greet`、`example.snippets`、`example.rust`、`example.notes` |

---

## 3. 运行时数据流

```
视图处理器
  │ 写信号 / 调用 feature service
  ▼
功能切片 ──► contract 端口 ──► agent.Runtime / base 服务
  │                                  │
  │                                  ├─ session_events（追加日志）
  │                                  ├─ LiveState（流式快照）
  │                                  └─ tasks / hooks / MCP
  ▼
订阅回调 ──► workbench/dispatch（按帧合并）──► 信号 ──► 视图重绘
```

- 窗口、路由与插槽由 `internal/workbench/shell` 绘制；`app` 只声明并注册自己拥有的区域。
- 流式回复写入 `LiveState` 与事件日志，订阅者拿到合并后的快照；界面按帧读取，
  不在 token 粒度重建视图。
- 后台 goroutine 不直接改视图状态，统一经 `workbench/dispatch` 投递到 UI 线程。
- `internal/base/bus` 提供有界队列、按 key 合并与 drop-oldest 语义，发布方永不阻塞。

---

## 4. 持久化

`<data>/veylo.db` 是唯一数据库。写连接一个，读连接池带 `query_only`；WAL 与
`synchronous=FULL` 保证 `tool.started` 一类恢复依据不会因崩溃丢失。

迁移按模块内嵌，记录在 `schema_migrations`；迁移前备份到 `<data>/backups/`，保留最近若干份。
打开比程序更新的数据库时按只读运行，写入返回 `ErrReadOnly`。

| 模块 | 表 |
| --- | --- |
| 会话 | `threads`、`session_events`、`session_snapshots`、`session_drafts`、`permission_rules` |
| 模型 | `model_profiles`、`model_roles` |
| 用量 | `usage_records` |
| 自动化 | `automation_jobs` |
| 工作区 | `workspaces` |
| 集成 | `integration_mcp_servers`、`integration_skill_state` |
| 插件 | `plugin_state`、`plugin_kv`、`plugin_grants` |
| WorkBuddy | `workbuddy_state` |
| 设置与基础设施 | `settings`、`setting_workspace_confirm`、`blob_refs`、`schema_migrations`、`schema_meta` |

blob 按内容寻址存放在 `<data>/blobs/<hash 前两位>/<其余>`，`blob_refs` 记录 owner；
GC 只删除超过安全窗口且无引用的文件。

数据目录：

| 路径 | 内容 |
| --- | --- |
| `<data>/veylo.db` | 全部结构化事实 |
| `<data>/plugins/` | 运行时插件包 |
| `<data>/plugin-data/` | 插件文件区 |
| `<data>/blobs/` | 内容寻址存储 |
| `<data>/agent/artifacts/` | agent 超限工具输出（`local://` 引用） |
| `<data>/backups/` | 迁移前备份 |
| `<data>/shadow/` | 影子 Git 快照 |
| `<data>/cache/wasm/` | 插件编译缓存 |
| `<data>/secrets/` | 钥匙串不可用时的凭据文件 |
| `<data>/logs/veylo.log` | 运行日志 |
| `<data>/memory/` | 用户级记忆 |
| `<data>/bin/` | 解包的工具（Windows 的 ripgrep） |

工作区级记忆与技能位于 `<workspace>/.veylo/`；技能还会从 `.zcode`、`.claude`、`.agents`
根目录发现。数据目录可用 `VEYLO_DATA_DIR` 隔离。

---

## 5. 关键机制

- **模块生命周期**：每个功能实现 `workbench.Module`（`Name`/`Migrations`/`Contribute`/
  `Start`/`Stop`）。`Contribute` 在注册表冻结前运行；窗口就绪后按固定顺序 `Start`，
  每模块 2 秒预算；关闭时按逆序 `Stop`，总预算 5 秒。
- **插槽**：界面扩展点由拥有者在 `contract/slot.go` 声明，模块与插件按
  `(分组, Rank, 来源, ID)` 排序贡献；独占插槽可被 `advanced.slot_preferences` 覆盖。
- **设置**：`base/setting` 提供 schema、作用域（用户/工作区）、受限键与工作区信任；
  工作区设置文件按内容哈希确认。
- **凭据**：数据库只存 `secret://<owner>/<name>` 引用；小值进系统钥匙串，大值用钥匙串内的
  数据密钥 AES-GCM 加密后写文件；日志、事件和子进程环境统一脱敏。
- **国际化**：`internal/locales` 是唯一生成的文案目录，`en` 为源语言，`zh-Hans` 为发布语言；
  插件与 bundled 扩展各自携带运行时目录；面向模型的提示词用英文并随代码版本化。
- **可观测性**：结构化日志带脱敏；`/settings/audit` 列出当前会话的工具决策、交互与变更记录；
  开发构建的 dock 提供 provider 调用轨迹；命令面板可导出脱敏诊断包。

---

## 6. 插件

插件是 `plugin.json` 加一个 wasip1 reactor 模块，由 wazero 在独立实例中执行；宿主按清单声明
授权，逐调用校验权限，连续三次失败自动停用。插件可以贡献工具、命令、插槽、设置、技能、
子代理、主题、hooks 和 MCP 服务器，界面输出为声明式树，由宿主在 UI 线程渲染。

清单、权限、ABI 与 PDK 的完整说明见 [PLUGINS.md](PLUGINS.md)。
