# ADR 0016: WASM + MCP 插件模型；宿主无头化

插件代码运行在 wazero 的 wasip1 沙箱，一份 .wasm 全平台通用，ABI 是句柄式 JSON 协议；需要原生进程的能力由清单声明的 MCP 服务器提供。插件宿主输出数据而非视图，因此可无头运行；plugin/view 是唯一同时看到插件与 UI 的包。宿主只保留这套 WASM 运行时。
