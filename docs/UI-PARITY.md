# UI parity map (Poietica source → Native UI)

The old repository is the authority for the visual design. This page records
where each visible value and structure comes from, so the Native UI rewrite can
be checked against the source instead of against a screenshot.

Implementation: `internal/app/design.go` (tokens, theme, chips, popovers) and
`internal/app/view.go` / `settings.go` / `plugins_view.go` / `tools_pages.go`
(composition).

## Tokens

| Poietica source | Used for | Values in the rewrite |
| --- | --- | --- |
| `packages/design-system/src/tokens/palette.css` | chrome/base palette | `#f3f3f3`, `#202020`, `#181818`, `#232323`, `#2a2a2a` |
| `tokens/light.css`, `tokens/dark.css` | semantic colors | `internal/app/design.go` `paletteFor` — background, chrome, sidebar accent, dividers, input, menu, primary, destructive, success, warning, selection |
| `tokens/assistant.css` `[data-assistant-skin]` | chat surfaces | 16 px prose, 1.625 line height, sunken user bubble, drawer surface for tool details, orange `#e46620` full-access ink |
| `tokens/typography.css` | fonts and sizes | Segoe UI/Inter; 19 px settings titles, 16 px prose, 14 px labels, 13 px controls, 12 px sidebar, 11 px descriptions, 10 px micro |
| `tokens/scales.css` | radii and shadows | 8/10/12/16/18 radii; Poietica lift shadow pair |
| `tokens/controls.css`, `tokens/rows.css` | control/row metrics | 32 px controls, 28 px chips, 32 px rows, 8 px inset, 8 px lead, 16 px icons |

MyGo's `ui.Theme` gets the same values in `poeticaTheme`; components read the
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
| nav labels 新建对话 / 代码审查 / 自动化 | same labels and order |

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
| 768 px prose column, 24 px gutter, 20 px stack | `contentWidth = 768`, list padding/gap |
| user bubble: max 32 rem, 10×14 padding, 12 radius, sunken surface | `messageRow` |
| tool activity: 16 px inline rows, action glyph, quiet text, expandable drawer | `toolRow`, `toolGroupSummary`, action-specific icons |
| turn seal: “已完成，用时…” | seal row at the first assistant message of the last turn |
| composer: 18 radius, hairline frame, Poietica lift shadow, 14 px editor, 32 px circular submit | `composerBox`, `pSendButton` |
| toolbar: ＋ / posture / plan chip / spacer / model / send | composer toolbar |
| posture pill: glyph + short name; 请求批准 / 帮我批准 / 完全访问 (orange) | `pPostureChip` |
| model pill: circular-arrows glyph + model name, popover of profiles | `pModelChip` |
| entry metadata strip: project + git branch | `metadataRow` |
| mascot: blue Emotion Ball with two white eyes | `mascot` (static approximation; the original is an animated runtime blob) |
| placeholder: 问我任何问题，输入 / 使用命令 | entry and conversation composers |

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

## Known differences

- Text is rendered by MyGo's native text stack (DirectWrite) rather than
  Chromium; glyph rasterization and line breaking can differ by a fraction of a
  pixel.
- The mascot is a static Native UI drawing of the blue ball; the original uses
  an animated runtime-generated blob.
- The reference screenshots show a resized sidebar (≈360 px); the source default
  is 280 px and the rewrite uses 280 px.
- Some product surfaces (right dock, browser, Python, MCP, skills) are not
  ported; see the scope section of `docs/ARCHITECTURE.md`.
