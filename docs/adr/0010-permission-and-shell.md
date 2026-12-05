# ADR 0010: 权限：硬性边界 → 规则 → 模式；Shell AST 分析

权限规则匹配 Plan 的 Targets，不匹配原始命令字符串，因此 shell(git status) 不会放行 rm -rf ~ ; git status。决策顺序：硬性边界（越界路径、受保护路径、动态目标）→ 每个 Target 的规则（deny>ask>allow）→ 模式默认表；Hook 只能收紧。POSIX Shell 用真实语法解析成简单命令，任何无法静态判断的写法标记 Dynamic，规则不能把 Dynamic 变成 Allow。
