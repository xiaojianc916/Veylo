# ADR 0009: 工具 Plan/Run 契约与四阶段执行管线

工具先 Plan 再 Run。Plan 声明 Effects、结构化 Targets、Access、Tracking 和 Preview，权限、并行调度、回滚和审批展示所需的信息都在执行前由工具自己给出。一批调用按准备（串行）→ 审批（串行、一次批量交互）→ 执行（按 Access 冲突分波次并行）→ 收尾（串行）处理；只有执行阶段并行，审批顺序与模型顺序一致。
