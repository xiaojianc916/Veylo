# ADR 0003: UI 线程模型与帧合并调度器

后台到 UI 只有一个入口 workbench/dispatch。Post 把函数排入队列，第一次入队调用 mygo.RunOnMain，drain 一次执行完并只 Invalidate 一次；距离上一帧不足一帧时延后。原因是 mygo 的 Window.Update 每次调用都会重建 Content，流式输出若逐个 delta 刷新会拖垮帧率。
