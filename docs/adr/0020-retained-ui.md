# ADR 0020: 保留式 UI 与失效路径

采用 MyGo 1.0 的保留式、信号驱动模型：`ui.View(func())` 在区域挂载时运行一次，之后由信号
绑定驱动更新。官方迁移文档：<https://mygo.run/zh/docs/ui/migration>。

## 决定

1. 组件与功能状态是构造函数创建一次的 `*ui.Signal`：`chatview.NewModel`、
   `automation.NewState`、`workspace.NewState`、`usage.NewState`、
   `integrations.NewState`、`modelsettings.NewModel`、`settingsui` 与 `pattern` 的字段。
2. 依赖状态的结构使用 `ui.Dynamic`、`ui.Show`、`ui.For`、`ui.DynamicOn`。对话时间线是独立
   动态区，流式文本只重建它；编辑器在它之外，焦点保持。
3. 悬停、按下、焦点、禁用、选中与非法外观使用 `s.Hover`、`s.Pressed`、`s.FocusVisible`、
   `s.Disabled`、`s.Checked`、`s.Invalid`、`s.When`，由引擎重绘。
4. 事件使用处理器 `OnClick`、`OnChange`、`OnSubmit`；控件参数使用信号。
5. 失效路径：`App.invalidate` 递增 `uiRev` 并调用 `win.Invalidate()`；根视图挂
   `ui.Watch(func() uint64 { return a.uiRev.Get() }, func(_, _ uint64) { a.tick() })`，
   `tick` 在 Watch 的 apply 中运行，负责排空 UI 队列、准备路由、同步 shell 可见性与待办动作。
   每个路由拆成写信号的 `prepare*` 与只绘制的半段；外观/语言变化递增 `themeRev`，由根视图的
   `ui.Dynamic` 重建主题作用域。
6. 测试在运行时断言模型：`internal/ui/uitest` 的 `uitest.New(t, view, w, h)` 包装
   `ui.NewTester`，测试结束时对 `tt.Untracked()`、`tt.OwnedWrites()`、`tt.StaticEffects()`
   任一非空即失败。
7. Markdown 始终使用 `markdown.Stream`，由 `Done` 收尾，保持块复用与揭示动画。
8. shell 使用 `State.Rev` 信号重绘侧栏、dock 与状态栏，保留普通字段读写。
9. `internal/ui/theme.Scope` 在窗口外只切换令牌栈，不触碰原生主题。
10. 颜色使用 `s.Color`、`s.RGBA`、`s.RGB`、`s.Hex`；判空用 `.IsSet()`。
11. `archcheck` 允许 `internal/ui` 依赖 `github.com/egoist/mygo/style`。
12. CI 增加 `go tool mygo vet` 闸门，检查视图体内的信号读取、处理器内的元素创建与处理器外的
    写入。

## 后果

- 视图不按帧运行，状态必须放在信号里；`mygo vet` 与 `uitest` 阻止回退。
- 令牌作用域必须比一帧活得更久：`Dynamic` 的 body、`Show` 的分支、`For` 的行在视图跑完后
  重建，此时 `Enter`/`Exit` 已出栈。`theme.T()` 回落到本帧结算的主题，深色窗口里的卡片不会
  画成浅色。
- 路由页不得在视图体里写信号：写信号会再次触发失效，加载完成后的 `invalidate` 可以形成
  自驱动循环。刷新由 `prepare*` 在 `tick` 中执行。
- 长回复基准（`BenchmarkLongReplyFrame`、`TestLongReplyFrameP95`）保持通过。
