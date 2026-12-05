# ADR 0014: 跨供应商 Opaque 数据与 Turn 边界切换

供应商专有数据（Anthropic thinking 块与签名、OpenAI reasoning item、加密内容）原样存入 core.Opaque，随消息事件持久化。只回传给同族且兼容的模型；异族丢弃推理内容，文本/工具调用/结果始终保留。模型只在 Turn 边界切换，因为 Anthropic 在 thinking 的工具循环中要求最后一条助手消息带原始 thinking 块。
