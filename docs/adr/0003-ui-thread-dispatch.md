# ADR 0003: UI 线程模型与帧合并调度器

后台到 UI 只有一个入口 workbench/dispatch。Post 把函数排入队列，第一次入队调用 mygo.RunOnMain，drain 一次执行完并只 Invalidate 一次；距离上一帧不足一帧时延后。原因是 mygo 的 Window.Update 每次调用都会重建 Content，流式输出若逐个 delta 刷新会拖垮帧率。

drain 收尾把 `scheduled` 置回 false 时必须重新检查队列：函数执行期间到达的 Post 看到 `scheduled` 为真，不会再安排帧，若不补一次 schedule，这份更新要等下一条无关的 Post 才执行。流式最后一帧（清掉运行态的那次快照）曾因此丢失，界面停在“进行中”，切页再回来才靠重建会话恢复。
