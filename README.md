# Veylo

Veylo 是一个单进程的 Go 桌面应用：界面由 [MyGo](https://github.com/egoist/mygo) Native UI 直接绘制，
内置自研 agent 负责执行任务，所有数据留在本地。

## 能力

- **对话**：按项目分组的线程，流式 Markdown、思考折叠、工具调用与审批卡片、插话、停止、重试、分支、导出。
- **权限姿态**：plan / ask / autoedit / auto 四档，按工具、目标与规则判定，可在会话中切换。
- **Agent**：工具契约与 Plan/Run 分离、上下文压缩、hooks、子代理、计划批准、结构化提问、崩溃后恢复会话。
- **模型**：OpenAI 兼容接口（OpenAI、DeepSeek、OpenRouter、Ollama 等）与 Anthropic Messages，另有离线 Demo 可跑通全流程。
- **右侧面板**：辅助对话、文件树、文件预览、审查、终端、浏览器、子代理，与主界面同一套外观。
- **工作区**：git 状态与 diff 审查、命令运行器、用量统计。
- **插件**：WASM 插件配权限清单与授权确认，MCP 接入外部服务；插件可以贡献工具、命令、面板、设置与主题。
- **自动化**：按间隔或每天在指定项目里新建对话并执行提示词。
- **本地数据**：SQLite 与内容寻址存储，凭据放在系统钥匙串；数据目录默认在用户配置目录下，可用 `VEYLO_DATA_DIR` 隔离实例。

## 运行

界面用 MyGo 的 Native UI 方案，由 Go 直接绘制，构建链只有 Go 工具链：mygo CLI 是
`go.mod` 里的 tool 依赖，`go tool mygo` 会按需拉取，不需要 Node 或 Bun。

```bash
go tool mygo doctor    # 检查本机工具链
go tool mygo dev       # 编译并启动开发版，改 Go 代码自动重建重启
go tool mygo build     # 正式产物到 build/
go tool mygo generate  # 重新生成 internal/locales/catalog_gen.go
go tool mygo i18n check # 校验 en / zh-Hans 文案
go tool mygo vet       # Go vet 与 Native UI 生命周期检查
```

`go run ./cmd/veylo` 可以不经 CLI 直接启动。

## 架构

模块化单体 + 垂直切片：`internal/app` 是组合根，业务按功能切片放在 `internal/features`，
跨切片契约在 `internal/contract`，设计系统在 `internal/ui`，外壳与插槽在 `internal/workbench`，
agent 是一个不依赖界面的纯库 `internal/agent`，插件运行时在 `internal/plugin`。
依赖方向由 `scripts/archcheck` 守护，任何越界都会让检查失败。

分层说明见 [docs/architecture/README.md](docs/architecture/README.md)，决策记录见 [docs/adr/](docs/adr/)。

## 文档

- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)：分层与包映射
- [docs/AGENT.md](docs/AGENT.md) / [docs/AGENT-ARCHITECTURE.md](docs/AGENT-ARCHITECTURE.md)：agent 运行时
- [docs/PLUGINS.md](docs/PLUGINS.md)：插件清单、权限与宿主 API
- [docs/UI.md](docs/UI.md)：令牌、主题与组件
- [docs/WORKBUDDY.md](docs/WORKBUDDY.md)：内置 WorkBuddy 反向代理

## 测试

```bash
go vet ./...
go test ./... -count=1
go run ./scripts/archcheck -strict
```

窗口级界面自动化由 MyGo 的 automation 插件驱动：`e2e` 构建标签链接插件，`MYGO_AUTOMATION`
指定套接字，正式构建不含该插件。`go run ./scripts/automation` 完成构建与启动，并在标准错误上
输出套接字路径与连接命令。

```bash
go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation  # 与 go.mod 的 MyGo 同版本
go run ./scripts/automation            # 启动可自动化实例，数据目录 .mygo/automation/data
mygo-automation open --socket <启动时打印的套接字路径>
mygo-automation snapshot -i
```

`go install` 的产物默认落在 `$(go env GOPATH)/bin`，该目录需在 PATH 中；升级 MyGo 后需重新安装，
客户端版本用 `mygo-automation version` 核对。

`go test -tags e2e ./e2e` 用同一套接口跑窗口端到端测试，需要设置 `VEYLO_E2E=1`。

CI 还会检查文案目录是否与源码一致、文案是否配对、SDK 与示例插件能否构建。
