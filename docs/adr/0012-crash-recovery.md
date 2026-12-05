# ADR 0012: 崩溃恢复规则：started 先行；从不自动重试

tool.started 在执行前同步落盘，数据库 synchronous=FULL。恢复时：没有 started 的调用补写 interrupted/executed=false；有 started 没有 finished 的补写 interrupted/executed=unknown 并提示模型检查状态；草稿文本保留为截断消息；未决交互过期；Turn 以 interrupted 结束；写入 recovery.applied。修复幂等。永不自动重试可能有副作用的调用。
