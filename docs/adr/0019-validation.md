# ADR 0019: 关键假设验证结论（V1–V9）

状态：部分结论为实测，其余标为未测，不把未验证的假设写成通过。

| # | 假设 | 结论 | 证据 |
| --- | --- | --- | --- |
| V1 | WASM 性能足够 | 部分实测 | `plugin/wasm` 与 `plugin/host` 测试用真实 wasip1 模块编译、加载并调用；单次调用与冷/热加载的上限有测试断言，但没有 5MB 模块的正式基准。 |
| V2 | mygo 主题行为符合预期 | 通过 | `ui/theme` 的解析缓存、作用域栈、`ScopeResolved` 与弹层继承由测试覆盖；每帧一次 `BeginResolved` 的 shell 路径在 app/view 测试中运行。 |
| V3 | 长回复渲染不卡 | 部分实测 | 时间线按 Markdown 段落/代码块拆行并使用 `ui.List` 虚拟化。`BenchmarkLongReplyFrame`（约 5 万 token、200 个代码块、1200×900）在保留式模型下测无信号变化的帧循环，本机约 4µs/帧；`TestLongReplyFrameP95` 的 100 帧 p95 低于 16ms 守卫。流式重建的帧成本与真实窗口的 GPU 提交未单独测量。 |
| V4 | Linux 钥匙串可用 | 未测（本机无 Linux） | 降级路径（内存/文件、显式警告、大值加密）有单元测试；GNOME/KDE/Flatpak 的真实行为未在本机验证。 |
| V5 | Windows Shell 方案可行 | 部分实测 | Shell 经 `base/proc`（Job Object、进程树、UTF-8 解码）执行。PowerShell 使用常驻 pwsh AST 辅助进程（首次使用时启动、之后复用）：本机复用解析约 6ms（低于 20ms 目标），首次包含进程启动约 2s；pwsh 不可用或脚本解析失败时降级为保守分词。macOS/Linux 上的 pwsh 行为未实测，cmd.exe 仍只有保守分词。 |
| V6 | 事件重放性能足够 | 部分实测 | 快照每 500 事件与关闭时写入，未知/新版本事件跳过；`BenchmarkSessionOpen`/`BenchmarkEventAppend` 提供基准（当前报告：重放 1000 个事件约 5.4ms，打开含 1000 轮的会话约 8.6ms），未在 10 万事件上记录 p99。 |
| V7 | 影子快照成本可接受 | 部分实测 | `change` 在 50k 文件或单次快照超过 1.5s 时降级为只检测，快照用独立 `GIT_DIR`。`TestSnapshotWorkspaceCost` 在本机（Windows）测得 5,000 文件首次快照约 0.94s，接近 1.5s 预算；5 万/20 万文件未测。 |
| V8 | Shell 解析器覆盖面足够 | 部分实测 | `TestCoverageMatrix` 用真实命令形式（ls/cat/grep/rg/git/find/读写工具）生成 2,390 例矩阵，每例叠加 10 种只读组合后缀：只读识别率 99.5%，写命令被判只读 0 例，120 个动态样例中 90 个标记为 Dynamic（其余按写命令保守处理）。矩阵由生成器产出，未使用真实用户命令日志。 |
| V9 | 插件面板不影响帧率 | 通过（架构 + 测试） | 面板只在 worker 执行，帧内只读快照；慢渲染有 300ms 进度阈值、5s 截止与快照替换，`plugin/view` 测试覆盖。没有 2s 慢面板的帧时基准。 |

结论：V2、V9 通过；V1、V3、V5、V6、V7、V8 部分实测；V4 仍未验证；V5 的首次启动成本（约 2s）高于解析目标，但它是每个进程一次而非每次命令。未验证项不得在文档或界面中声称达标。
