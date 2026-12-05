# ADR 0002: contract 契约层的进入门槛

跨功能共享的类型、事件和接口放在 internal/contract；每个文件标注 owner。进入门槛：只有出现第二个消费方或要暴露给插件时才从消费方包搬进 contract，避免它变成杂物间。contract 只依赖 kit，因此任何层都能引用而不产生环。
