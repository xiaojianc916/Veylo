# Poietica (Go · MyGo Native UI)

Poietica 的**完全重写**：单进程 Go 应用，界面由 [MyGo](https://github.com/egoist/mygo)
Native UI 直接绘制，agent 核心参考 [ZCode](https://github.com/zai-org/ZCode) 的
query loop / 权限 / 工具契约设计，插件是**运行时插件系统**（JavaScript，落盘即加载）。

旧项目 `D:\xiaojianc\poietica` 只作为产品与视觉参考，未被修改；新项目位于本目录，
没有沿用旧的 Electron 三进程、微内核装配或构建期功能拼装。

---

## 特性

- **原生桌面外壳**：36px chrome、280px 侧栏、16px 圆角主内容卡片、Windows 风格窗口
  按钮、Poietica 浅/深色令牌（颜色、字号、间距、圆角、阴影均取自旧项目
  `packages/design-system/src/tokens`）。
- **对话主线**：线程列表（按项目分组）、流式 Markdown、思考折叠、工具调用抽屉、
  审批卡片、排队/插话、停止、重试、分支、重命名、置顶、归档、删除、导出 Markdown。
- **右侧辅助面板**（与旧版同构）：560px 可拖拽卡片、40px 标签条、启动器、全屏；
  面板为辅助对话、文件树、文件预览、审查、终端、内置浏览器、**子代理**；设置页
  另有**技能文档**面板。辅助对话是隐藏的 `side=1` 线程，不进侧栏；标签按对话保存。
- **Agent 运行时**（ZCode 风格）：
  - 五种协作姿态：**Plan / Build / Edit / YOLO / Guarded**；
  - 工具契约：`readOnly`、`destructive`、`sideEffect`、`permission`、`risk`、
    `alwaysAsk`、超时与输出上限；
  - 上下文预算与 microcompact（旧工具输出降级、丢弃最老轮次）；
  - steer（插话进当前 turn）与 follow-up 队列；
  - PreToolUse / PostToolUse hooks（由运行时插件提供）；
  - 只读子代理 `agent_task`，带独立转录、状态与停止，并作为右侧「子代理」标签组展示；
  - `submit_plan` 计划待批准（批准/修改/否决）与 `ask_user` 结构化提问面板；
  - 大工具输出落到 artifact 文件，模型只拿预览；
  - provider 瞬时错误重试。
- **模型提供商**：OpenAI-compatible（OpenAI、DeepSeek、OpenRouter、Ollama…）、
  Anthropic Messages API、离线 Demo。
- **运行时插件**：goja 沙箱、权限清单、工具 / 命令 / 事件 / 原生声明式面板、
  文件监听热重载、禁用/启用、插件私有存储。
- **WorkBuddy 反向代理（官方内置插件）**：编译进二进制的 Go 插件，在「插件」页
  显示为官方内置，设置入口是「反向代理」。浏览器登录 WorkBuddy 账号、查看积分与
  每日签到、首选账号与冷却轮换，并在本机注册一个只监听 loopback 的 OpenAI 兼容
  反代；对话模型自动写回「模型」页。详见 [docs/WORKBUDDY.md](docs/WORKBUDDY.md)。
- **自动化**：按间隔或每天在指定项目里新建对话并执行提示词，可启停、立即运行、查看上次/下次时间。
- **本地数据**：SQLite（线程、消息、run、审批、用量、provider、插件状态、自动化）。
- **工作区工具页**：git 状态与 diff 审查、非交互命令运行器、用量统计。
- **设置**：通用/外观/模型/模型角色/智能体/记忆/个性化/插件/技能/MCP/电脑控制/
  反向代理/用量/已归档/授权管理/存储/关于，分组、行高与控件度量照旧版。
- **界面**：按 Poietica 的深/浅色令牌、36px chrome、280px 侧栏、浮动圆角主卡、
  16px 对话正文与分组式设置页复刻；主界面文案为中文。

## 运行

需要 **Go 1.27.3+**（`go.mod` 会自动下载 toolchain）和 Bun/Node 仅在开发
MyGo CLI 时需要。

```bash
go run ./cmd/poietica
# 或使用 MyGo CLI（开发模式；main 见 mygo.json）
go tool mygo dev
```

构建（产物统一放 `build/`，不要落在仓库根目录）：

```bash
go tool mygo build                              # 正式产物：build/
go build -o build/poietica.exe ./cmd/poietica  # 快速单文件构建
```

数据目录默认 `%APPDATA%\Poietica`；设置 `POIETICA_DATA_DIR` 可隔离开发/测试实例。
首次启动会写入内置示例插件，并把 SQLite、插件、日志与工具产物放在该目录下。

## 架构

```
cmd/poietica/main.go        参数解析 → app.Run；不含业务逻辑
internal/kit                无业务小工具（id、errs、clock、syncx、fsx、jsonx）
internal/base               基础设施（paths、logx、db、blob、bus、setting、secret、proc）
internal/app                组合根 + Native UI（shell、对话、设置、插件、审查、用量）
internal/agent              门面：Engine、live run、审批、队列、交互工具
internal/agent/runtime      Turn 循环：上下文、流式模型、工具调度、steer、压缩
internal/agent/core         事件、投影、Turn 状态机、工具调度器、错误分类
internal/agent/session      事件日志、会话 fork/rewind、文件检查点
internal/agent/execution    工具执行管线：Hook、权限、超时、artifact、读状态
internal/agent/permission   同步策略 + 异步 broker + 持久化规则
internal/agent/context      system/meta-user 上下文 Section、AGENTS.md、环境
internal/agent/compact      microcompact、摘要压缩、CompactBoundary
internal/agent/subagent     子代理定义/策略/生命周期（前台、后台、steer、通知）
internal/agent/hooks        Pre/PostToolUse 等生命周期 Hook 与工作区信任
internal/agent/mcp          MCP stdio 客户端与工具注册
internal/agent/skills       提示词技能加载与 skill 工具
internal/agent/memory       项目记忆索引、recall、提取
internal/agent/tasks        后台任务注册表与 <task-notification>
internal/agent/model        模型角色、重试、收集、摘要
internal/agent/providers    OpenAI-compatible / Anthropic / Demo（流式 SSE）
internal/tools              内置工具与工作区路径约束
internal/workbuddy          WorkBuddy 客户端、本地反代、账号轮换（官方内置插件）
internal/plugins            goja 运行时、manifest、权限、面板、热重载
internal/store              SQLite 仓储与迁移
internal/domain             实体与不变量
internal/platform           数据目录、日志
docs/ARCHITECTURE.md        分层、数据归属、插件系统、UI 组成
docs/AGENT.md               Agent 运行时总览与 ZCode 对应
docs/AGENT-ARCHITECTURE.md  Agent 完整架构（事件、Turn、工具、权限、压缩、子代理、MCP…）
docs/UI.md                  Native UI 架构、右侧面板、首页、设置页
docs/UI-PARITY.md           视觉令牌、几何与旧项目源码的对应表
docs/PLUGINS.md             运行时插件作者指南
docs/WORKBUDDY.md           WorkBuddy 官方内置插件：协议、反代与模型注册
```

依赖方向单向：`domain ← store/tools/providers ← agent/plugins ← app ← main`。
没有 Electron、没有 IPC 帧、没有前端构建产物、没有构建期 generated 装配清单。

## 测试

```bash
go vet ./...
go test ./... -count=1
```

测试覆盖：SQLite 仓储、搜索/分支/回滚、权限决策表、审批允许/拒绝、Plan 模式拒绝写入、
steer/follow-up、上下文压缩、子代理、插件生命周期/权限/热重载/面板 schema、Native UI
真实视图渲染与离线 Demo 对话、侧栏导航、右侧面板（文件树/预览/终端键盘输入/辅助对话/子代理/
按对话保存）、计划与提问面板、技能文档面板，以及全部设置页。

## 运行时插件

插件放在 `<数据目录>/plugins/<id>/`：

```json
{
  "id": "thread-stats",
  "name": "Thread Stats",
  "version": "1.0.0",
  "entry": "main.js",
  "permissions": ["threads:read", "ui:panel", "ui:commands"]
}
```

```js
host.ui.panel({ id: "stats", title: "Thread Stats" }, (inputs) => ({
  type: "column",
  children: [
    { type: "heading", text: "Thread Stats" },
    { type: "text", text: "Threads: " + host.threads.list().length },
  ],
}));
```

内置示例：`hello-panel`、`thread-stats`、`word-count`（agent 工具）、`event-log`
（事件 + 存储）。完整 API 见 [docs/PLUGINS.md](docs/PLUGINS.md)。

## 本轮重写范围

已端到端实现：线程与消息、流式对话、Markdown、工具调用与审批、五种权限姿态、
队列与插话、停止/重试/分支/导出、provider 管理、用量、自动化、git 审查、
命令运行器、运行时插件、设置与 Native UI 外壳。

未移植（不是本次架构要求）：旧的 Electron 自动更新 UI、内置 Chromium 浏览器、
PTY 交互终端、随包 Python、MCP/Skills 注册表、OS 凭据库。插件系统与工具注册表
是这些能力后续接入的扩展点；旧仓库保持原样可继续参考。
