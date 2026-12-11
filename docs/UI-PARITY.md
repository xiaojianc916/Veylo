# UI parity map (Veylo source → Native UI)

The legacy surface is the authority for the visual design. This page records
where each visible value and structure comes from, so the Native UI rewrite can
be checked against the source instead of against a screenshot.

Implementation: `internal/app/design.go` (tokens, theme, chips, popovers) and
`internal/app/view.go` / `dock.go` / `settings.go` / `settings_pages.go` /
`skills.go` / `interactions.go` / `plugins_view.go` / `tools_pages.go`
(composition).

## Tokens

| Veylo source | Used for | Values in the rewrite |
| --- | --- | --- |
| `packages/design-system/src/tokens/palette.css` | chrome/base palette | `#f3f3f3`, `#202020`, `#181818`, `#232323`, `#2a2a2a` |
| `tokens/light.css`, `tokens/dark.css` | semantic colors | `internal/app/design.go` `paletteFor` — background, chrome, sidebar accent, dividers, input, menu, primary, destructive, success, warning, selection |
| `tokens/assistant.css` `[data-assistant-skin]` | chat surfaces | 16 px prose, 1.625 line height, sunken user bubble, drawer surface for tool details, orange `#e46620` full-access ink |
| `tokens/typography.css` | fonts and sizes | Segoe UI/Inter; 19 px settings titles, 16 px prose, 14 px labels, 13 px controls, 12 px sidebar, 11 px descriptions, 10 px micro |
| `tokens/scales.css` | radii and shadows | 8/10/12/16/18 radii; Veylo lift shadow pair |
| `tokens/controls.css`, `tokens/rows.css` | control/row metrics | 32 px controls, 28 px chips, 32 px rows, 8 px inset, 8 px lead, 16 px icons |

MyGo's `ui.Theme` gets the same values in `veyloTheme`; components read the
`palette` directly where MyGo has no matching semantic slot.

## Shell

Source: `packages/workbench/src/layout.ts`, `styles.css`, `parts.css`,
`parts/sidebar-footer.tsx`, `parts/workspace-sidebar.tsx`.

| Source | Rewrite |
| --- | --- |
| `WORKSPACE_LAYOUT.chrome.height = 36` | 36 DIP chrome row, `view.go titleBar` |
| sidebar default `280` (`ui-kernel/src/services/layout.ts`) | 280 DIP sidebar, settings sidebar also 280 |
| `card.gap = 8`, `card.cornerRadius = 16` | main content card inset 8 right/bottom, radius 16 |
| custom window controls, close `#c42b1c` | 46×36 titlebar buttons; `TitleBarHidden` + `HideWindowButtons` |
| sidebar nav rows: 32 high, 12 px, 8 inset, 10 radius, `#e7e8e8`/`#313131` selection | `pNavRow` |
| footer: 28 px help + settings icon buttons | settings/help buttons at the sidebar footer |
| nav labels 新建对话 / 代码审查 / 自动化 | 新建对话 / 插件 / 自动化; 插件 replaces the reference's code review entry |

## Thread list

Source: `features/conversation/src/ui/threads/view/assistant-threads.css`,
`threads-header.css`, `assistant-thread-list.tsx`.

- 32 DIP rows, 10 DIP radius, 13 px titles, 10 px times, sidebar accent on
  hover/selection, 8 px list inset, 32 px text inset (8 lead + 16 icon slot +
  8 gap).
- Workspace headers show the folder glyph + project basename.
- More than eight threads in a workspace produce `展开其余 N 个会话`.
- “项目” header carries search, view options and add icon buttons.
- Time is always visible at the row's trailing edge; the running state shows a
  spinner (the original uses a state dot).

## Chat

Source: `conversation-kit/src/styles/surface.css`,
`styles/composer-frame.css`, `features/conversation/src/ui/threads/view/thread-title-menu.css`,
`timeline/view/*.css`.

| Source | Rewrite |
| --- | --- |
| conversation header: 40 high, title menu left with laptop glyph + chevron, panel control right | `conversationHeader` |
| ZCode max-w-6xl reading column, 24 px gutter, pt-14/pb-5 turn stack | `ContentWidth = 1152`, `TurnTopGap` / `FlowGap` / `TextGap` |
| user bubble: max-w-xl (576), 16×12 padding, 12 radius (4 top-right), surface + hairline | `userBubble` |
| work items: 16 px inline summary rows on a 16 DIP rhythm, expandable folds | `workRow`, `reasoningRow`, `fold` |
| work status line over a finished turn's folded process: 已工作 N 秒, border-b | `statusRow`, `choose` |
| consecutive summaries fold into one group line (已查阅/已执行/已修改) | `groupRow`, `groupStatistics` |
| work in progress: 工作 orb, shimmering 工作中, elapsed clock | `busyRow`, `loadingOrb`, `elapsed` |
| composer: 16 radius, hairline frame, Veylo lift shadow, 14 px editor, 32 px circular submit | `composerBox`, `pSendButton` |
| toolbar: ＋ / posture / plan chip / spacer / model / send | composer toolbar |
| posture pill: glyph + short name; 请求批准 / 帮我批准 / 完全访问 (orange) | `pPostureChip` |
| model pill: circular-arrows glyph + model name, popover of profiles | `pModelChip` |
| entry metadata strip: project + git branch | `metadataRow` |
| mascot: blue Emotion Ball with two white eyes | `mascot` (static approximation; the original is an animated runtime blob) |
| placeholder: 问我任何问题，输入 / 使用命令 | entry and conversation composers |
| plan dock above the composer: 计划待批准, plan path, 查看计划正文, 否决 / 修改… / 批准 | `planPanel` |
| question panel replacing the composer: 1/2 + tag, prompt/body, numbered options, 其他, note, 跳过这题 / 下一题 / 提交, dismiss | `questionPanel` |

## Timeline

Source: `packages/ui/src/v4/ConversationTimeline.tsx`,
`ConversationTurnGroup.tsx`, `ConversationRowView.tsx`,
`conversationTurnWorkSegments.ts`, `conversationAssistantWorkItems.ts`,
`ToolCallBlocks/{ToolLayout,ToolSummaryRow}.tsx`, `renderers/{execute,read,edit,
search,web-fetch,skill}.tsx`, `ai-elements/{reasoning,chat-loading,message}.tsx`,
`styles.css` (`[data-conversation-work-items]`, `animated-gradient-text`).

| Source | Rewrite |
| --- | --- |
| `max-w-6xl` column, `px-4 @md:px-6`, `pt-14`, `pb-5`, `gap-5` | 1152 DIP column; per-row gaps: turn 56, flow 20, work 16, group 8, loading 12, prose 16 |
| work items `flex flex-col gap-1` + `> * + * { padding-top: 12px }` | `WorkGap = 16`, rows carry their own top padding |
| user bubble `max-w-xl rounded-xl rounded-tr-xs border bg-surface px-4 py-3 text-ui-base` | 576 wide, radii 12/4, 16×12, `Bg.Surface`, 14 DIP at 1.5 |
| summary row `inline-flex items-center gap-2 text-ui-base`, icon `size-4`, chevron `opacity-0 group-hover:opacity-100` | `workRow`: 16 icon, 8 gaps, `rowFaint` arrow revealed by `GroupHover`, every label brightens on row hover |
| execute row: `SquareTerminal` + 已执行/正在执行 + command `text-foreground-subtlest truncate`; failure word after it | `describeTool("shell")`, `rowFaint` command, status word |
| read row: `Search` + 已读取 + file chip (icon + name at `text-foreground`) | `describeTool("read")` file chip |
| reasoning: brain + 思考 + `持续了 N 秒`, streaming `正在思考` with the newest line | `reasoningSummaryChildren` |
| reasoning panel: `pt-3`, `ml-2 border-l pl-3.5`, `max-h-60`, subtlest pre-wrap | `reasoningRow` panel; 4 DIP top inside a group |
| executed command card: `rounded-xl border bg-panel px-4 py-3`, `$` + mono command (3 lines), output (5 lines, `leading-5`) | `toolDetail`, `commandLine`; 14 DIP mono at 20 DIP lines |
| finished turn: `已工作 N 秒` + `border-b border-border/50 pb-2`, process folded unless the turn has no answer | `statusRow`, `foldOpen` default `!hasText` |
| summary group: representative icon + `已查阅/已执行/已修改` statistics, `mt-2 ml-2 pl-4 border-l`, `max-h-[16lh+30*4px]`, `gap-2` | `groupRow`, capped at 456 DIP |
| running indicator: 20 DIP orb in a 16 DIP slot, shimmer text 工作中, mono seconds | `loadingOrb` (105-point sphere morphing to Z every 8.24 s), `comp.ShineText`, `elapsed` |
| prose: `space-y-4 whitespace-normal`, 14 DIP at the inherited 1.5 line height | split Markdown rows at 16 DIP, `markdownOptions` 1.5 |
| turn navigator: 24 DIP rail at the left, 12 DIP shift of the transcript, 10 DIP slots of 12×2 ticks, ≥2 questions and 864 DIP of pane, ridge 2.6/1.7/1.25 capped at 2× | `turnRail`, `railTick`; the rail's hover card is not built |

Known gaps, on purpose for now: `ConversationAssistantTextActions` (copy, fork
and feedback on hover), the user row's hover actions, file diff counts and
per-file previews on edit rows, per-thought durations (the engine keeps no
per-row timestamps, so the label uses ZCode's “持续了几秒” fallback), the
navigator's hover card, the failure word's dotted underline and tooltip, the
fold and roll animations, the streaming summary's edge masks, and the
tool-specific cards beyond the shell and file ones (workflow, subagent, MCP,
CUa). `TestPreviewTimeline` (gated by `VEYLO_PREVIEW`) renders the running,
finished, open, grouped, detail, two-turn and rail-hover states as PNGs.


## Trajectory view

Source: `dsh-client-ui-trajectory/src/client` (`TrajectoryView.tsx`,
`TrajectoryToolbar`, `TrajectoryTimeline`, `TrajectoryTable` and
`TrajectoryTable.module.css`), plus the conversation's View tab row in
`dsh-client-ui-conversation/src/client/skeleton/ConversationSession.tsx` and
`ConversationRoot.module.css`.

The trajectory is the open conversation's second view, not a dock panel
(dev builds only). The title bar carries a segmented 对话 / 轨迹 switch: a
sunken track with a raised active pill, Veylo's own treatment of the
reference's underlined tabs.

| Source | Rewrite |
| --- | --- |
| View tab labels 对话 / 轨迹; selected view persists per session | `Model.ShowTrace`, `Model.ViewMode`, `viewSwitch`; the app wires `tracePanel` as `TraceView` |
| 32 DIP toolbar: 时长 + three fold actions, 164 DIP search field | `traceToolbar`, `traceDurationToggle`, `traceFoldAction` |
| 50 DIP three-lane timeline, 44 DIP labels, 30 DIP ledger rows | `traceTimeline`, `traceRow` |
| First column 84 DIP for Chinese, 122 otherwise; kind tag 19 high | `traceEventColumnWidth`, `traceTagHeight` |
| Selected row `interactive-bg-active`, 3 DIP selection rail | `traceRow` selected state |
| Details aside `clamp(320px, 38%, 440px)`, 0.5 DIP left border | `traceDetails` |
| Details header 42 high, 12/8 inset, kind tag + 第 N 轮 · 第 M 步 + × | `traceDetailHeader` |
| Detail tabs 34 high, 9 inline padding, blue active + 2 DIP underline | `traceDetailTabs` |
| Summary fields on a 94 DIP label column, 22 DIP rows, 14 DIP inset | `traceField`, `traceOverviewSection` |
| 预览: 思考 quote with a 2 DIP left rule, answer Markdown, tool calls | `traceMessagePreview`, `traceThinkingToggle` |
| 请求计时: start, total, first token, generation, throughput | `traceTimingRows` |
| 原始内容: the event payload | `traceDetailRaw` |

The engine records the per-request metadata the card needs on each assistant
message: `core.MessageTrace` keeps the request's start, first-token and
completion stamps, its `TokenUsage` (including reasoning tokens where the
provider reports them) and whether usage was reported at all. Older logs have
no trace; the card then shows its event-derived start and 未记录 for the
fields the request did not measure. `TestPreviewTracePanel` (gated by
`VEYLO_PREVIEW`, `VEYLO_PREVIEW_DETAIL` adds the inspector) renders the ledger
and the detail card as PNGs.


## Right auxiliary dock

Source: `packages/workbench/src/parts/auxiliary-dock.tsx`,
`auxiliary-menu.tsx`, `auxiliary.css`, `ui-kernel/src/services/layout.ts`
(`DEFAULT_PANEL_WIDTH = 560`, `LAYOUT_LIMITS.right = [320, 800]`),
`parts/regions.tsx`.

| Source | Rewrite |
| --- | --- |
| 560 DIP dock, resizable 320–800, 8 DIP gap, 16 radius card | `dockDefaultWidth`, `ui.Split` + `SplitGap(8)`, `rightDock` |
| 40 DIP tab strip, 12 left / 16 right inset, 4 gap | `dockTabStrip` |
| tab: 24 high, min 96 / max 176, 6 radius, 12 px, 14 icon | dock tab row |
| active tab fixed `#262626` in both themes | `DockTabActive` |
| icon swaps to close on hover | tab close button |
| plus menu of offers | `dockPlusButton` + `popover` |
| fullscreen maximizes the dock, hides the main card | `dockFullscreenButton`, `view` |
| launcher: 320 max, 40 high rows, `--ui-launcher`, dark hover `#2a2a2a` | `dockLauncher` |
| offers: 辅助对话 / 文件 / 审查 / 终端 / 浏览器 | `dockOffers` |
| 子代理组: engine sessions as tabs, opened by the tool card or automatically while running | `allDockTabs`, `openSubagentTab`, `subagentPane` |
| 技能文档 pane: settings-only, no tab strip, 34 DIP breadcrumb bar, Preview/Source switch, facts table + prose | `skillDocumentPane`, `settingsDockVisible` |
| dock state per thread | `dockState.Sets[threadID]` |
| settings dock only on its own page | not needed yet: no settings pane ships |

## Settings

Source: `packages/design-system/src/settings.css`, `settings-primitives.tsx`,
`packages/workbench/src/settings-nav.css`.

- Settings-mode sidebar: 返回 + grouped 12 px navigation rows, 14 px group gaps,
  footer help/settings buttons.
- 720 DIP centered content column, 28/32/56 padding, 19 px / 640 title.
- Group label 11 px / 600 above a 10-radius card surface; rows 11×14 padding,
  13 px / 500 labels, 11 px descriptions, hairline dividers inset 14 px; dark
  divider `#353535`.
- General: 对话 / 安全 / 模型 / 运行时 / 重置 groups with the same row roles
  (modifier-send, completion notification, delete confirmation, default model,
  runtime, reset).
- Controls: 40×22 switch, 190 px model dropdown, 32 px inputs and number
  fields.

### Settings pages

| Old page (`settingsPages`) | Rewrite |
| --- | --- |
| `preferences.general` | 通用: same row roles |
| `preferences.appearance` | 外观: functional 颜色模式 (system/light/dark), language and motion rows |
| `models.catalog` | 模型: profiles, default model, add/edit/delete |
| `models.roles` | 模型角色: default/secondary model roles (快速任务, 深度思考, 子任务 wired to subagents, 视觉, 标题生成) |
| `agent-settings.memory` | 记忆: enable/confirm switches, workspace `AGENTS.md`, long-term notes |
| `agent-settings.persona` | 个性化: tone, language, links to the system prompt and workspace rules |
| `extensions.skills` | 技能: runtime-plugin roster + the settings-only 技能文档 pane |
| `extensions.mcp` | MCP: installed server, search, count, add-server entry, empty state |
| `agent-settings.capabilities` | 电脑控制: 电脑操控 / 浏览器控制 switches and the risk group |
| `workbuddy.accounts` | 反向代理: proxy switch/address, WorkBuddy account entry and empty state |
| `conversation.archived` | 已归档 |
| `policy.grants` | 授权管理 |
| `usage.overview` | 用量 |
| `platform.storage` | 存储 |
| `platform.about` | 关于 |

## Known differences

- Text is rendered by MyGo's native text stack (DirectWrite) rather than
  Chromium; glyph rasterization and line breaking can differ by a fraction of a
  pixel.
- The mascot is a static Native UI drawing of the blue ball; the original uses
  an animated runtime-generated blob.
- The reference screenshots show a resized sidebar (≈360 px); the source default
  is 280 px and the rewrite uses 280 px.
- The right dock is ported (files, preview, review, terminal, browser, side
  chat, subagents, skill document), but the terminal is a one-command runner
  rather than a PTY (cmd output is decoded from the OEM code page on Windows)
  and the browser is a MyGo `WebView` rather than Chromium with DevTools.
- Plan and question panels are native equivalents of `PlanDock` and
  `QuestionPanel`; the question footer is one row rather than the original's
  split tail, and answers are returned to the waiting tool call as JSON.
- The MCP client backend and the Python runtime are not ported: the MCP page
  and its built-in server entry exist, but remote servers enter through the tool
  registry extension point. Skills are the runtime plugin roster. See
  `docs/ARCHITECTURE.md` and `docs/UI.md`.
