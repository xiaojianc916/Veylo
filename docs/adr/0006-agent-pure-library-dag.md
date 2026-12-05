# ADR 0006: Agent 纯库 + 内部 DAG + 会话 actor 单写者

Agent 不依赖 mygo、database/sql 和 base，可在任何 Go 测试里无头运行。内部依赖是显式 DAG：core ← llm/tool/policy/hook/store/prompt；exec 汇聚它们；loop ← session ← 根门面。会话所有可变状态归一个 actor goroutine，只有它向日志追加事件，Seq 严格递增，因此不需要锁。
