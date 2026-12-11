# ADR 0021: Grep 内置 ripgrep 16（Windows），Go 实现回退

状态：已采纳（2026-12-11）

## 背景

`builtin/fs/grep` 一直是纯 Go 实现：`filepath.Walk` 遍历 + `regexp` 逐行匹配。它满足工具契约，但和模型熟悉的 ripgrep 语义有差距：不读 `.gitignore`/`.ignore`、不判二进制文件、单线程、没有 PCRE2，大仓库下明显更慢。ZCode 的 Grep 走 ripgrep（Node 侧打包 WASM，桌面端内置 `rg` 原生二进制），自研 agent 要对齐这条能力线。

## 决定

- Windows amd64 构建用 `//go:embed` 内置官方 ripgrep 16.0.0（MIT / Unlicense 双许可），首次使用时解包到 `<data>/bin/rg-16.0.0.exe` 再执行。升级 ripgrep 只需改 `scripts/ripgrep` 里的版本号与归档 sha256，重跑脚本。
- `internal/agent/tools/ripgrep` 负责内置、`Available` 与版本化解包；`scripts/ripgrep` 负责下载、校验、写入 `bin/<goos>-<goarch>/`、许可证、`VERSION` 与 `version_gen.go`。
- `tools.Options.RgBinDir` 由组合根传入（`platform.Paths.Bin`）；为空、平台没有内置构建、或 rg 起不来时，Grep 回到原 Go 实现，工具契约不变。
- 参数映射对齐 ZCode 的 adapter：`--no-config --hidden --color=never --no-heading --with-filename --max-columns 500`、排除 VCS 目录、`-e <pattern> -- <target>`；content 用 `--json`，files 用 `--files-with-matches`，count 用 `-c`。

## 理由

- 语义与性能：`.gitignore`/`.ignore`、隐藏文件开关、二进制判定、并行遍历一次到位，结果与 `rg` 命令行一致。
- 单二进制：不要求用户安装 `rg`，也不依赖 PATH 里是否有，符合应用「一个 exe 带走」的发布方式。
- 只内置 Windows：发布矩阵里 Linux/macOS 构建不增加体积；仓库只多一个 4.07MB 的 `rg.exe`，CI 的 ubuntu check 继续覆盖 Go 回退路径。

## 未采用

- **系统 `rg`**：用户机器上有没有、是什么版本都不可控，语义会飘。
- **WASM + wazero**：官方没有 rg 16 的 wasm 产物，自建需要 zig + cargo-zigbuild；且 wasm 版无 PCRE2、比原生慢。ZCode 只用它服务 Node CLI。

## 后果

- 仓库与发布物 +4.07MB；首次 Grep 会在数据目录写一个 exe（与 ZCode、VS Code 的做法一致，可能触发杀软扫描）。
- 搜索结果开始遵守 ignore 文件；`-o` 从「一行内多个匹配挤在同一前缀」改为每个匹配一行（rg/ZCode 语义）；超长行按 500 列截断。
- 升级 ripgrep = 改脚本 → `go run ./scripts/ripgrep` → 提交二进制、许可证与 `VERSION`；哈希不匹配时脚本直接失败。
