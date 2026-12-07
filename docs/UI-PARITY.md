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
| ZCode max-w-6xl reading column, 24 px gutter, pt-14/pb-5 turn stack | `ContentWidth = 1152`, `TurnTopGap` / `RowGap` |
| user bubble: max 36 rem, 12×16 padding, 12 radius (4 top-right), surface + hairline | `messageRow` |
| tool activity: 16 px inline rows, kind + target + status, expandable 240 DIP drawer | `toolRow`, `reasoningRow` |
| turn seal: “已完成，用时…” | seal row at the first assistant message of the last turn |
| composer: 16 radius, hairline frame, Veylo lift shadow, 14 px editor, 32 px circular submit | `composerBox`, `pSendButton` |
| toolbar: ＋ / posture / plan chip / spacer / model / send | composer toolbar |
| posture pill: glyph + short name; 请求批准 / 帮我批准 / 完全访问 (orange) | `pPostureChip` |
| model pill: circular-arrows glyph + model name, popover of profiles | `pModelChip` |
| entry metadata strip: project + git branch | `metadataRow` |
| mascot: blue Emotion Ball with two white eyes | `mascot` (static approximation; the original is an animated runtime blob) |
| placeholder: 问我任何问题，输入 / 使用命令 | entry and conversation composers |
| plan dock above the composer: 计划待批准, plan path, 查看计划正文, 否决 / 修改… / 批准 | `planPanel` |
| question panel replacing the composer: 1/2 + tag, prompt/body, numbered options, 其他, note, 跳过这题 / 下一题 / 提交, dismiss | `questionPanel` |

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
