# ADR 0015: 工具命名规则

规范 ID 与模型名分离：规范 ID 存日志（builtin/<ns>/<name>、plugin/<id>/<name>、mcp/<server>/<tool>），模型名由规则派生，字符集 [A-Za-z0-9_-]，最长 64，超长加规范 ID 哈希后缀。冲突时内置名保留，冲突的非内置双方都加哈希后缀，结果与注册顺序无关。每个 Turn 冻结 ToolSet 并记录摘要。
