# Veylo (Go · MyGo Native UI)

Veylo 是单进程 Go 应用，界面由 [MyGo](https://github.com/egoist/mygo) Native UI 直接绘制；
自研 agent **Veylo** 的运行时在 `internal/agent`，query loop、权限与工具契约参考
[ZCode](https://github.com/zai-org/ZCode) 的设计；插件是**运行时插件系统**（当前为
JavaScript，P5 将迁到 WASM + MCP）。

> **重构进行中**：仓库正按 v2 方案迁移到模块化单体 + 垂直切片 + 插槽外壳 + 纯 Go
> Agent 库 + WASM/MCP 插件。新架构的地基、设计系统、外壳库与新 Agent 运行时已经
> 落地并有测试；当前可运行的应用仍在使用迁移前的旧引擎与旧外壳，功能切片（P4）
> 与插件迁移（P5）尚未开始。状态与下一步见
> [docs/architecture/STATUS.md](docs/architecture/STATUS.md)。

---

## 特性

- **原生桌面外壳**：36px chrome、280px 侧栏、16px 圆角主内容卡片、Windows 风格窗口
  按钮、Veylo 浅/深色令牌（颜色、字号、间距、圆角、阴影由 `internal/ui/token` 与
  `internal/ui/theme` 统一定义）。
- **对话主线**：线程列表（按项目分组）、流式 Markdown、思考折叠、工具调用抽屉、
  审批卡片、排队/插话、停止、重试、分支、重命名、置顶、归档、删除、导出 Markdown。
- **右侧辅助面板**（与主界面同构）：560px 可拖拽卡片、40px 标签条、启动器、全屏；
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
  反向代理/用量/已归档/授权管理/存储/关于，分组、行高与控件度量保持同构。
- **界面**：按 Veylo 的深/浅色令牌、36px chrome、280px 侧栏、浮动圆角主卡、
  16px 对话正文与分组式设置页复刻；主界面文案为中文。

## 运行

需要 **Go 1.27.3+**（`go.mod` 会自动下载 toolchain）；Bun/Node 只在用 npm 包装的
CLI 时需要。

两种方式运行同一条 CLI，版本各自固定：

| 方式 | 版本来源 | 命令 |
| --- | --- | --- |
| Go 工具链 | `go.mod` 的 `tool github.com/egoist/mygo/cmd/mygo`（v0.11.1） | `go tool mygo <cmd>` |
| Bun / npm | `package.json` 的 `devDependencies.mygo-cli`（0.11.1） | `bun run <cmd>` 或 `./node_modules/.bin/mygo` |

两处版本必须与 `github.com/egoist/mygo` 保持一致（当前 v0.11.1）。CLI 的 1.0.0-beta
线面向 1.0 的 Native UI 模型，`mygo generate` 会生成依赖 `i18n.Say` 的新版 catalog，
与本仓库 0.11.1 的 `i18n` 包不兼容，所以 `package.json` 与 `go.mod` 都钉在 0.11.1；
升级 MyGo 时三者一起升。

```bash
bun install            # 安装 mygo-cli 与对应平台的原生二进制
bun run doctor         # 检查 go / bun / WebView2 / NSIS / signtool / gh
bun run dev            # = mygo dev：编译并启动 Veylo Dev，改 Go 代码自动重建重启
bun run build          # = mygo build：正式产物（build/windows-amd64）
bun run generate       # = mygo generate：重写 internal/locales/catalog_gen.go
bun run i18n           # = mygo i18n check：校验 en / zh-Hans 文案目录
bun run vet            # = mygo vet：Go vet + Native UI 生命周期检查
```

`go run ./cmd/veylo` 仍可直接跑，不经过 CLI。构建产物统一放 `build/`，不要落在
仓库根目录：

```bash
go tool mygo dev                        # 与 bun run dev 等价
go tool mygo build                      # 与 bun run build 等价
go tool mygo build -skip-installer      # 跳过 NSIS 安装包，快 13s 左右
go build -o build/veylo.exe ./cmd/veylo # 快速单文件构建
```

数据目录默认 `%APPDATA%\Veylo`；设置 `VEYLO_DATA_DIR` 可隔离开发/测试实例。
首次启动会写入内置示例插件，并把 SQLite、插件、日志与工具产物放在该目录下。

## 架构（重构中）

本项目正在按 `D:\重构方案\项目重构方案v2.md` 迁移：模块化单体、功能垂直切片、
`contract` 契约层、三层令牌、插槽外壳、纯 Go Agent 库与 WASM/MCP 插件。完整的分层、
包映射、与方案的偏差以及剩余工作见
[docs/architecture/README.md](docs/architecture/README.md) 和
[docs/architecture/STATUS.md](docs/architecture/STATUS.md)；决策记录见
[docs/adr/](docs/adr/)。

```
cmd/veylo/main.go        参数解析 → app.Run；单实例锁、数据目录、日志
internal/app                组合根与外壳（主题解析、路由、窗口）
internal/kit                无业务小工具（id、errs、clock、syncx、fsx、jsonx）
internal/base               基础设施（db、blob、bus、setting、secret、proc、paths、logx）
internal/contract           跨功能契约：线程/工作区/模型/用量 + 插槽表
internal/locales            生成的文案目录（en 源语言、zh-Hans）
internal/ui/{token,theme,icon,comp,pattern,gallery}   设计系统
internal/workbench/{dispatch,slot,command,shell,route,settingsui}  外壳
internal/agent              纯库：core、llm、tool、policy、hook、store、prompt、
                            change、exec、loop、session、tools
internal/bundled/workbuddy  WorkBuddy 官方内置扩展（模块 + 页面 + 模型注册）
scripts/archcheck           依赖规则守护（go/packages）
assets/themes               内置主题 JSON
```

阶段状态（详细清单见 STATUS.md）：

| 阶段 | 状态 |
| --- | --- |
| P0 地基 | 完成：kit、base、单实例、archcheck、API Key 进钥匙串 |
| P1 设计系统 | 完成：外壳每帧解析主题并用令牌绘制，`design.go` 已删除；画廊 dev 路由待做 |
| P2 外壳 | 库完成并测试；app 仍自建外壳（已令牌化），`workbench/shell` 与插槽接入待做 |
| P3 Agent | 完成：工具、提示源、子代理（前台/后台）、限流、schema 方言、黄金轨迹、崩溃注入、子会话恢复 |
| P4 功能切片 | 完成：七个功能切片、App 上帝对象消失、WorkBuddy 迁到 `bundled` |
| P5 扩展 | 未开始：WASM/MCP 宿主、sdk、示例插件 |

`go run ./scripts/archcheck -strict` 是门禁：没有 baseline，任何依赖违规都会失败。

## 测试

```bash
go vet ./...
go test ./... -count=1
```

CI（`.github/workflows/ci.yml`）另外要求 catalog 是最新的，因此本地提交前跑：

```bash
go tool mygo generate
git diff --exit-code -- internal/locales/catalog_gen.go
go tool mygo i18n check
go run ./scripts/archcheck -strict
```

测试覆盖：Agent 事件轨迹与崩溃注入、工具 Plan/Run、权限决策、四阶段执行、上下文压缩、
会话恢复/分叉、SQLite 仓储与事件日志、各功能模块与设置页、WorkBuddy 页面与模型注册、
Native UI 无窗口渲染（含浅色/深色截图检查）。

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

未纳入（不是本次架构要求）：Electron 自动更新 UI、内置 Chromium 浏览器、PTY 交互终端、
随包 Python、MCP/Skills 注册表、OS 凭据库。插件系统与工具注册表是这些能力
后续接入的扩展点。
