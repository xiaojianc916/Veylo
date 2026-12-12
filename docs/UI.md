# 界面

窗口是一棵 MyGo 1.0 保留式 Native UI 树：视图在区域挂载时运行一次，控件跟随绑定的信号更新。
没有 React 树、DOM 或 CSS 级联；`internal/app` 与功能切片提供视图函数，`internal/ui/token`
持有令牌，MyGo 用平台文本栈与 GPU 渲染器绘制。

---

## 1. 保留式模型

- **状态放在信号里**：控件绑定的字段是 `*ui.Signal[T]`，由构造函数创建一次
  （`chatview.NewModel`、`automation.NewState`、`workspace.NewState`、`usage.NewState`、
  `integrations.NewState`、`modelsettings.NewModel`、`settingsui`）。普通字段只在挂载时读取。
- **结构由动态区域决定**：依赖状态的结构使用 `ui.Dynamic`、`ui.Show`、`ui.For`、
  `ui.DynamicOn`。流式文本只重建时间线，编辑器在时间线之外，焦点不丢。
- **外观是样式状态**：`s.Hover`、`s.Pressed`、`s.FocusVisible`、`s.Disabled`、`s.Checked`、
  `s.Invalid`、`s.When` 由引擎重绘，不需要重跑视图。
- **事件是处理器**：`OnClick`、`OnChange`、`OnSubmit`；控件接收信号
  （`ui.TextInput(sig)`、`ui.Checkbox(sig, label)`）。
- **失效是显式的**：`App.invalidate` 递增 `uiRev` 并调用 `win.Invalidate()`；根视图挂
  `ui.Watch(func() uint64 { return a.uiRev.Get() }, func(_, _ uint64) { a.tick() })`，
  `tick`（排空 UI 队列、路由准备、shell 可见性、待办动作）在 Watch 的 apply 中运行。
  每个路由拆成写信号的 `prepare*` 半段与只绘制的半段；外观和语言变化递增 `themeRev`，
  由根 `ui.Dynamic` 重建主题作用域。
- **主题作用域比一帧长**：`Dynamic` 的 body、`Show` 分支与 `For` 行在视图运行后、`Enter`/`Exit`
  出栈后重建，`theme.T()` 回落到本帧结算的主题。令牌作用域栈只在 UI 线程构建期有效。
- **运行时断言**：`internal/ui/uitest.New(t, view, w, h)` 包装 `ui.NewTester`，测试结束时对
  `tt.Untracked()`、`tt.OwnedWrites()`、`tt.StaticEffects()` 任一非空即失败。`go tool mygo vet`
  在 CI 中检查视图体内的信号读取、处理器内的元素创建与处理器外的写入。

---

## 2. 窗口与外壳

```
shell.chrome()                     36 DIP
 └─ body
     ├─ sidebar                     280 DIP（220–360 可拖拽）
     ├─ main card                   右侧/底部 8 DIP 间距，16 DIP 圆角
     │   └─ route.page 插槽
     │       ├─ /、/chat、/chat/*、/threads/*   对话
     │       ├─ /settings/*                   设置
     │       ├─ /plugins、/automations         扩展、自动化
     │       ├─ /workspace、/review、/terminal  文件、审查、终端
     │       └─ /gallery                       开发构建
     └─ dock                        560 DIP（360–900 可拖拽），可在聊天路由打开
```

| 度量 | 值 | 位置 |
| --- | --- | --- |
| chrome 高度 | 36 | `workbench/shell/metrics.go` |
| 侧栏宽度 | 280，范围 220–360 | 同上 |
| 主卡间距（右 / 下）/ 圆角 | 8 / 16 | 同上 |
| dock 宽度 | 560，范围 360–900 | 同上 |
| dock tab 条 / tab | 40 / 24，宽 96–176 | 同上 |
| 图标按钮 | 28，小型 24 | 同上 |
| 窗口按钮 | 46×36 | 同上 |
| 对话阅读列 | 1152 | `conversation/view` |
| 首页草稿列 | 672，左右各 24 | 同上 |
| 用户气泡最大宽 | 576 | 同上 |
| 设置内容列 | 720 | `workbench/settingsui` |

- 主卡与 dock 卡片使用 16 圆角；右侧与底部保留 8 DIP 间距，左侧由侧栏或 8 DIP 间距决定。
- 全屏 dock 隐藏主卡，保留侧栏。
- 窗口标题栏由视图绘制，原生标题栏隐藏。
- 侧栏导航为 新建对话 / 插件 / 自动化，下方是项目分组的线程列表、搜索与显示选项。
- 状态栏是 `shell.statusbar.item` 插槽区域（26 DIP），当前默认不显示。

### 右侧 dock

`internal/workbench/shell` 负责 tab 条、全屏与布局；面板由插槽贡献：

| 面板 | 贡献者 | 行为 |
| --- | --- | --- |
| 辅助对话 | `conversation.dock.side-chat` | 在当前线程下创建隐藏的 `side` 线程，复用同一 agent 运行时 |
| 文件 | `workspace.dock.files` | 工作区目录树、过滤、文件预览（只读，256KB 上限，二进制检测） |
| 审查 | `workspace.dock.review` | Git 状态列表与 diff |
| 终端 | `workspace.dock.terminal` | 非交互命令运行器：命令输入、输出、运行状态 |
| 浏览器 | `app.dock.browser` | MyGo `WebView`；地址栏补全协议，无法识别时转搜索 |

- tab 条：12 DIP 左内边距、16 右内边距、4 间距；tab 高 24，选中背景为
  `state.selectedInactive`（浅色 `#e7e8e8`、深色 `#313131`），悬停显示关闭按钮。
- 加号按钮打开面板菜单；全屏按钮切换 dock 全屏；没有 tab 时显示居中的启动列表。
- dock 状态是 shell 级状态（宽度、打开的 tab、当前 tab、全屏），在任何聊天线程间共享。
- `Ctrl+Alt+B` 切换 dock；全部快捷键在设置 → 快捷键（`app.settings.shortcuts`）。

---

## 3. 首页与对话

### 首页

- 内容卡内垂直居中，最大宽度 `672 + 48`。
- 组合器卡片：18 DIP 圆角、hairline 边框、Raised 阴影、14 px / 1.625 编辑器、2–10 行、
  32 DIP 圆形发送。
- 工具栏：＋ / 批准姿态 / 模型 / 发送。
- 卡片下方的 shelf 显示项目名与分支，点击项目打开文件夹选择器。
- 工作区未选择时显示警告行，发送禁用。

### 对话

- 头部 40 DIP：笔记本图标 + 标题菜单（置顶、重命名、导出、删除）；开发构建在标题旁提供
  对话 / 轨迹视图切换；右侧是 fork 按钮与 dock 开关。
- 时间线：`ui.List` 稳定行键、`FollowEnd`、全宽滚动容器、1152 阅读列；轮次间距 56，
  flow 20，work 16，group 8，加载 12，正文 16。
- 用户消息：右对齐、最大 576、12×16 内边距、12 圆角（右上 4）、下沉表面与 hairline 边框。
- 助手消息：14 px / 1.75 Markdown，流式与完成后都走 `markdown.Stream`，由 `Done` 结束；
  思考折叠行高 240；工具行按类型显示图标、目标与状态，抽屉高 240。
- 消息操作：悬停显示复制与从该轮继续（fork），操作经 `conv.message.action` 插槽渲染。
- 组合器：固定在底部，时间线保留“组合器高度 + 48 DIP”的底部空间，卡片下方 16 DIP 由背景
  遮罩覆盖；工具栏含 ＋、姿态、模型与发送/停止。列表不在末尾时出现“跳到最新”。
- 交互卡片：显示在组合器上方。审批卡列出工具与效果，按钮为 全部拒绝 / 拒绝并停止 /
  始终允许 / 全部允许；提问卡显示问题与选项按钮；计划审查显示计划正文与 拒绝 / 批准；
  MCP elicitation 按 schema 生成输入卡。已过期的交互仍可回答。
- 轨迹视图：开发构建中按轮次与步骤展示事件账本、请求计时、预览与原始 payload。

---

## 4. 设置

侧栏切换为设置导航：返回行、分组行、16 DIP 组间距、底部帮助与设置按钮。内容列为 720 DIP，
标题 19 px，组标签 11 px，行内标签 13 px，分隔线 inset 14 DIP（深色 `#353535`）。
控件：开关、190 DIP 下拉、32 DIP 输入框。

| 分组 | 页面 |
| --- | --- |
| 应用 | 通用、外观、快捷键、Veylo（agent）、记忆、个性化、模型、模型角色 |
| 扩展 | 插件、技能、MCP、子代理、电脑控制、反向代理 |
| 系统 | 用量、已归档、存储、关于 |

- 通用：默认姿态、完成通知、删除确认、默认工作区等。
- 外观：跟随系统 / 浅色 / 深色、对比度、跟随强调色、界面缩放、预览。
- 模型：供应商配置、默认模型、能力与定价、凭据引用；模型角色绑定主、快速、压缩、子代理。
- 记忆：开关、确认、工作区 `AGENTS.md` 与长期记忆。
- 个性化：语气、语言与系统提示链接。
- 技能：发现的 `SKILL.md`、按路径启用状态；插件、MCP、子代理各自独立页面。
- 反向代理：WorkBuddy 账号与本地端点。
- 用量：总量、按日、按模型与成本；已归档：归档线程的恢复与删除；存储：数据库、数据、
  插件与 artifact 目录；关于：版本、运行环境、数据目录。

---

## 5. 令牌与主题

`assets/themes/veylo.json` 是内置主题：色彩、字体与派生种子按浅色/深色变体声明。
`internal/ui/token` 定义 `Set`（颜色、文本样式、间距、圆角、尺寸、边框、阴影、动效、语法、
diff、终端 ANSI），`internal/ui/theme` 负责解析：

- 三层令牌：原始刻度、语义令牌、组件令牌；组件只读语义层。
- 主题是 JSON，内置与第三方同格式；解析输出不可变 `Resolved`，按输入哈希缓存。
- OKLCH 种子派生、显式覆盖、对比度修复、无障碍变换（文本缩放、减少动效、减少透明）。
- `theme.T()` 读取当前帧的作用域；`theme.PushScope`/`PopScope` 只在 UI 线程构建期使用。
- 令牌由 `archcheck` 守护：非令牌包不得写 `ui.*` 颜色字面量。

视觉基准是 Veylo 设计系统的令牌文件（`tokens/palette.css`、`light.css`、`dark.css`、
`assistant.css`、`semantic.css`、`controls.css`、`rows.css`、`scales.css`、
`settings.css`）；映射结果在内置主题与 `internal/ui` 组件中。关键角色：

| 角色 | 浅色 | 深色 |
| --- | --- | --- |
| 画布 / 主卡 | `#ffffff` | `#181818` |
| 表面 / 输入 | `#ffffff` / `#ffffff` | `#232323` / `#2a2a2a` |
| chrome | `#f3f3f3` | `#202020` |
| 下沉表面 | `#f4f4f4` | `#242424` |
| 边框 / 分隔线 | `#e0e0e0` / `#ededed` | `rgba(255,255,255,.16)` / `#353535` |
| 强调色 | `#006edc` | `#5e9fe8` |
| 危险 / 关闭悬停 | `#c42b1c` | `#c42b1c` |
| 完全访问标记 | `#e46620` | `#e46620` |

字体：界面 Segoe UI，代码 Consolas。文本样式由 `token.TextStyles` 提供，组件使用
`PageTitle`、`Body`、`Label`、`Caption`、`Micro`、`Code` 等语义档位。

---

## 6. 状态与重绘

- 应用与功能状态放在信号中；视图读取信号，处理器写信号。
- 后台 goroutine 不直接改视图状态，统一经 `workbench/dispatch` 投递到 UI 线程。
- 订阅回调每帧合并一次：携带会话事件的批次拿投影快照，纯 token 批次只更新 `LiveState`。
- 时间线行由 memo 驱动：token 到达时只重建正在流式的那一行，已完成行保留元素与测量高度。
- `LiveState` 表示仍在流式的步骤；步骤提交后清空，视图同时从 live 文本前部切掉已提交内容。
- 列表使用稳定 key，选择、滚动与文本状态随条目移动。

---

## 7. 渲染差异

- 文本由 MyGo/DirectWrite 栅格化，换行位置可能与 Chromium 相差不足一像素。
- 浏览器面板是 MyGo `WebView`，没有 DevTools；终端一次运行一条命令，没有 PTY。
- 文件树隐藏 `.git`，不解析 `.gitignore`；过滤只搜索已加载的目录。
