# ADR 0011: Hook 只能收紧，失败时升级为询问

Hook 是扩展点，权限判定由策略层完成。只有用户级 Hook 的 allow 能把 Ask 降为 Allow；任何 Hook 都不能覆盖 Deny 或硬性边界。PreToolUse 失败视为要求询问（无头会话视为拒绝）；其他事件失败忽略并记录诊断。用户级 Hook 可声明 failure:block。连续失败 5 次自动停用。
