# 状态

## 检查命令

以下命令在本机执行；需要桌面或 Linux 的行单独标注。CI 在 Ubuntu 上重复并额外覆盖 `-race`、
`staticcheck`、文案目录新鲜度、SDK 与示例插件构建。

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | 通过 |
| `go vet ./...` | 通过 |
| `go test ./... -count=1` | 通过 |
| `go run ./scripts/archcheck -strict` | 0 违规 |
| `go tool mygo vet` | 通过 |
| `go tool mygo i18n check` | `en` / `zh-Hans` 各 745 条，配对完整 |
| `VEYLO_E2E=1 go test -tags e2e ./e2e` | 需要可交互桌面；CI 仅手动触发 |
| `go test -race ./internal/kit/... ./internal/base/... ./internal/agent/...` | CI 执行；本机 MinGW 链接器不支持 `-race` |

## 已测量的假设

ADR 0019 记录 V1–V9 的结论、数字与证据：

- 通过：V2（主题解析、作用域与弹层继承）、V9（插件面板在 worker 渲染，帧内只读快照）。
- 部分实测：V1（WASM）、V3（长回复渲染）、V5（Windows Shell）、V6（事件重放）、
  V7（影子快照）、V8（Shell 解析覆盖）。
- 未测：V4（Linux 钥匙串）。

基准报告由 `go run ./scripts/agentbench` 生成到 `docs/benchmarks/`，记录套件版本、
提交与环境。

## 未完成项

### Agent

- Chat Completions 适配器把推理内容保存为文本；Responses 与 Anthropic 适配器保存可回放的
  opaque 块。
- 视频 part 未实现；图像与 PDF 已在三套适配器编码。
- `web_search` 走 DuckDuckGo HTML；provider 原生搜索未接入。
- 手动压缩只有 `Actor.Compact` API，没有界面入口；partial compact 未实现。
- 会话叶指针导航（`Actor.Navigate`）没有界面入口；时间线提供从某一轮继续（fork）。
- 标题生成、goal continuation、记忆自动提取与合并未接入。
- reviewer 模型未接入；`auto` 姿态直接放行，没有自动复核。
- 没有 OS 级沙箱：read/write 目标受策略约束，shell 仍可执行读取凭据目录的命令。

### 平台

- 更新器未接入：MyGo 的 Updater 只安装经签名并配置 feed 的构建，仓库尚无发布签名与更新通道。
- 终端是单命令运行器，没有 PTY；浏览器是 MyGo `WebView`，没有 DevTools。
- 窗口端到端测试需要可交互桌面，常规 CI 不阻塞在它上面。
