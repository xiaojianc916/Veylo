# Native UI architecture

The window is one MyGo 1.0 retained Native UI tree. Views run once, when a
region mounts, and the widgets follow the signals they bind; nothing rebuilds
the tree per frame. There is no React tree, no DOM, no CSS cascade:
`internal/app` is a set of view functions, `internal/ui/token` holds the design
tokens, and MyGo paints the result with the platform's text and GPU renderer.

### 0. Retained model (MyGo 1.0)

MyGo 1.0 replaced the immediate-mode engine: `ui.View(func())` runs its body
once per mount, and a change repaints only what a signal drives. The migration
is documented at <https://mygo.run/zh/docs/ui/migration>; the rules this code
follows are:

- **State lives in signals.** Every field a widget binds to is a
  `*ui.Signal[T]` owned by the app or a feature model, created once by a
  constructor (`chatview.NewModel`, `automation.NewState`, …). Plain fields are
  read once, at mount.
- **Views are dynamic regions, not per-frame functions.** A part whose
  structure depends on state is wrapped in `ui.Dynamic(func(){ …signal.Get()…
  })`, `ui.Show`, `ui.For` or `ui.DynamicOn`. Streaming text rebuilds only the
  transcript; the composer sits outside it and keeps the editor's focus.
- **Looks are style states.** Hover, press, focus, disabled, checked and
  invalid faces are `s.Hover(…)`, `s.Pressed(…)`, `s.FocusVisible(…)`,
  `s.Disabled(…)`, `s.Checked(…)`, `s.Invalid(…)`, `s.When(cond, …)`, so the
  engine repaints them with no view run. Style attributes are packed with
  `s.Of`; the chained element modifiers of 0.x are gone.
- **Events are handlers.** `el.Clicked()` became `el.OnClick(func(){…})`,
  `Changed()` became `OnChange`, `Submitted()` became `OnSubmit`; widgets take
  signals instead of pointers (`ui.TextInput(sig)`, `ui.Checkbox(sig, label)`).
- **The theme outlives the frame.** MyGo remakes a `Dynamic` body, a `Show`
  branch and a `For` row after the view run, when the `Enter`/`Exit` scope is
  gone. `theme.T()` therefore falls back to the theme the frame settled on, not
  to the neutral light set; a page that writes signals in its body used to lose
  the scope and paint white cards inside a dark window.
- **Invalidation is explicit.** `App.invalidate` bumps `uiRev` and calls
  `win.Invalidate()`. The root view installs
  `ui.Watch(func() uint64 { return a.uiRev.Get() }, func(_, _ uint64) { a.tick() })`,
  so `tick` — the pre-frame work: queued UI updates, route preparation, shell
  visibility, pending row actions — runs in a Watch apply, never in a view body.
  Every route is split into a `prepare*` half (writes signals, runs from `tick`)
  and a draw-only half (runs in the view). Appearance and language changes bump
  `themeRev`, which remakes the shell's theme scope through the root
  `ui.Dynamic`. `mygo vet` (run in CI) reports signal reads in a view body,
  element creation in handlers, and writes outside handlers.
- **UI tests assert the model at run time.** `uitest.New(t, view, w, h)` wraps
  `ui.NewTester` and, when the test ends, fails on any untracked read, signal
  write outside a handler, or Watch that returned before reading a signal
  (`tt.Untracked()`, `tt.OwnedWrites()`, `tt.StaticEffects()`). Every UI test
  file uses it — no test creates a raw `ui.NewTester`. The static checks miss
  some of these; the workspace tree and the model-settings banners were only
  found this way.

This document is the map from the legacy surfaces to the new functions.

```
view()                                   internal/app/view.go
 ├─ titleBar (36 DIP chrome)
 └─ Row (chrome surface)
     ├─ sidebar (280 DIP)                view.go / settings.go
     ├─ main card (8 DIP gap, radius 16) view.go
     │   └─ router
     │       ├─ home                    view.go
     │       ├─ conversation            view.go
     │       ├─ settings                settings.go
     │       ├─ review / terminal       tools_pages.go
     │       ├─ usage                   tools_pages.go
     │       ├─ automations             automations.go
     │       └─ plugins                 plugins_view.go
     └─ right dock (when open)          dock.go
         ├─ tab strip / launcher
         └─ pane: chat | files | file | review | terminal | browser
```

---

## 1. Shell geometry

| Value | Source | Implementation |
| --- | --- | --- |
| 36 DIP chrome | `WORKSPACE_LAYOUT.chrome.height` | `titleBar` |
| 280 DIP sidebar | `ui-kernel/services/layout.ts` | `sidebar` / `settingsSidebar` |
| 8 DIP card gap | `WORKSPACE_LAYOUT.card.gap` | `mainArea`, dock column |
| 16 DIP card radius | `WORKSPACE_LAYOUT.card.cornerRadius` | main card, dock card |
| 46×36 window buttons | custom chrome | `windowButton` |
| 560 DIP dock, 320–800 | `DEFAULT_PANEL_WIDTH`, `LAYOUT_LIMITS` | `dockDefaultWidth`, `ui.Split` |

When the dock is closed the main card keeps its 8 DIP gap on the right and
bottom. When it opens, `ui.Split` with `SplitGap(8)` supplies the gap between
the two cards; the dock column keeps its own 8 DIP right/bottom gap. That is
why `mainArea(..., docked)` drops its right padding only in the docked case.

Fullscreen hides the main card but keeps the sidebar, as the original's
`data-auxiliary-fullscreen` rule does; the dock then takes the remaining width.

---

## 2. Right auxiliary dock

`internal/app/dock.go`.

### State

```go
dockState {
  Width, Fullscreen, MenuOpen
  Sets map[threadID]*dockSet  // per-owner, like Veylo's dock bookkeeping
  Files, Preview, Browser
  Side map[threadID]*sideChat
}
dockSet { Open, Active, Tabs []dockTab }
```

A set belongs to one thread. Switching threads restores that thread's tabs and
open state; the home and settings surfaces have no dock. The dock is hidden on
`/`, `/settings/*`, `/review` and the other full pages.

### Tab strip (40 DIP)

- inset: 12 DIP left, 16 DIP right; 4 DIP gaps.
- tab: 24 DIP high, 96 minimum / 176 maximum, 6 radius, 12 px label, 14 px icon.
- active surface: fixed `#262626` in both themes; active ink is fixed light
  (`#f2f2f2`) because the surface does not follow the theme.
- close control appears on tab hover, replacing the icon slot's spare width.
- plus button opens the pane menu; the fullscreen button toggles the dock.
- the strip has no close control: the panel toggle pinned to the window's
  top-right corner opens and closes the dock, and the dock's width glides with
  the layout curve.
- no tab open: the launcher is a centered 320 DIP column of 40 DIP rows, each
  left-aligned icon and title (`--ui-launcher` / hover `#2a2a2a` in dark).

### Pane offers

| Pane | Source | Behavior |
| --- | --- | --- |
| 辅助对话 | `dockSideChat` | creates a hidden `side = 1` thread under the current thread; streaming, tools, approvals and model picker reuse the engine |
| 文件 | `dockFiles` | lazy directory tree of the current workspace; `.git` hidden; filter over loaded entries |
| 文件预览 | `dockFilePreview` | one tab per file, read-only monospace, 512 KB bound, binary detection |
| 审查 | `dockReview` | git status list + diff; same data as the review page |
| 终端 | `dockTerminal` | non-interactive command runner; output, command field, running state |
| 浏览器 | `dockBrowser` | MyGo `WebView`; address bar normalizes URLs and falls back to search |
| 子代理 | `subagentPane` | engine `SubagentSession` tabs appear while `agent_task` runs; transcript, status, stop; autosurfaced by the first running session |
| 技能文档 | `skillDocumentPane` | settings-only pane on `/settings/skills`; no tab strip; breadcrumbs, Preview/Source, facts + Markdown |

Side threads never appear in the sidebar: `Store.ListThreads` adds `side = 0`
unless the caller asks for side threads. They are deleted with their parent.

### Interaction

- Header panel button toggles the dock (label 打开辅助面板 / 收起辅助面板).
- `Ctrl+Alt+B` toggles, `Ctrl+Alt+C` opens side chat, `Ctrl+Shift+E` files,
  `Ctrl+Shift+G` review, `Ctrl+\`` terminal.
- Dock tab selection is a plain state write; no route change, so the timeline
  keeps streaming behind the dock.
- Resizing uses `ui.Split` (`FirstMin 360`, `SecondMin 280`,
  `SecondMax 800`); the divider is the split's invisible grip over the 8 DIP
  gap.

---

## 3. Home

`view.go: home`.

- Full-height column on the content card.
- Centered column, maximum 720 DIP (672 px draft + 24 px gutters each side).
- 128 DIP Emotion-Ball mascot, two white eyes, fixed blue in both themes.
- Composer card: 16 radius, hairline frame, two lift shadows, 14 px
  editor with 1.625 line height, min 2 / max 10 lines, 32 DIP circular send.
- Toolbar: plus, approval posture, optional goal chip, spacer, model chip,
  send.
- Metadata strip below the composer: project folder + git branch; clicking the
  project opens the folder picker.
- If no workspace is selected, a warning row explains why send is disabled.
- Goal mode adds a second input for the persistent goal.

---

## 4. Conversation

`view.go: conversation`, `timeline`, `messageRow`, `composerDock`.

- Header: 40 DIP, laptop glyph + title menu (pin, rename, fork, export, copy
  id, archive, delete), right-side dock toggle, both on the card's own gutter.
- Timeline: `ui.List` with stable row keys, `FollowEnd`, full-width scroll
  container (a wheel over either gutter scrolls), 1152 DIP reading column,
  56 DIP turn top, 20 DIP flow gap, and ZCode's 4 DIP gap between consecutive
  tool/reasoning rows.
- User message: right-aligned, 576 DIP max, 12×16 padding, 12 radius with a
  4 DIP top-right corner, sunken surface with a hairline border, 14 px prose.
- Assistant message: Markdown at 14 px / 1.75 (streamed while live, final view
  after), folded reasoning rows (思考 + the last streaming line, 240 DIP
  panel), compact tool rows, error parts.
- Tool row: 16 px kind glyph, kind + target + status, chevron, and a 240 DIP
  expandable drawer with the tool output.
- Composer dock: a floating card over the transcript, 12 DIP above the last
  message at the end and with a soft lift shadow; the transcript scrolls
  behind it and the 16 DIP strip below the card is masked. The shell is
  16 DIP with a toolbar for plus, posture, plan/goal, steer, model and
  send/stop.
- Scroll: a round “Jump to latest” control floats above the composer when the
  list is not at the end.
- Plan dock: the waiting `submit_plan` tool shows 计划待批准, plan path,
  collapsible prose, and 否决 / 修改… / 批准. Approving leaves plan mode and
  resumes the run.
- Question panel: `ask_user` replaces the composer with a 1/N pager of
  numbered options, an optional 其他 field, a note field, 跳过这题 and
  下一题 / 提交, plus a dismiss control.

---

## 5. Settings

`settings.go`.

- Sidebar swaps to settings navigation: 返回 row, 12 px grouped rows, 14 DIP
  between groups, footer help/settings.
- Content: 720 DIP centered column, 28/32/56 padding, 19 px / 640 title,
  11 px / 600 group labels.
- Group surface: 10 radius, 1 px card frame, rows 11×14, 13 px / 500 labels,
  11 px descriptions, hairline dividers inset 14 DIP (`#353535` in dark).
- Controls: 40×22 switch, 190 DIP dropdown, 32 DIP inputs and number fields.

Pages (sidebar order):

| Group | Pages |
| --- | --- |
| app | 通用, 外观 |
| agent | 模型, 模型角色, 智能体, 记忆, 个性化, 插件, 技能, MCP, 电脑控制, 反向代理 |
| system | 用量, 已归档, 授权管理, 存储, 关于 |

通用 uses the original row roles: modifier-send, completion notification,
delete confirmation, default model, per-purpose model link, runtime summary,
reset. 模型角色 binds profiles to fast/deep/subagent/vision/title roles (the
subagent role is read by `agent_task`). 记忆 manages the memory switches,
workspace `AGENTS.md` and long-term notes; 个性化 owns tone, language and links
to the system prompt. 技能 lists runtime plugins and opens the 技能文档 pane; MCP
shows the built-in automation server and the extension point; 电脑控制 holds the
capability switches and risk copy; 反向代理 holds proxy configuration and the
account entry. 已归档 lists archived threads with restore/delete; 授权管理 lists
recent allow/ask decisions and the tool-contract rule; 存储 shows the database,
data, plugin and artifact directories.

---

## 6. Tokens

`design.go` mirrors `packages/design-system/src/tokens`:

| Role | Light | Dark |
| --- | --- | --- |
| background / content card | `#ffffff` | `#181818` |
| chrome / sidebar | `#f3f3f3` | `#202020` |
| sidebar accent | `#e7e8e8` | `#313131` |
| card | `#ffffff` | `#232323` |
| sunken | `#f4f4f4` | `#242424` |
| divider | `#e0e0e0` | `rgba(255,255,255,.16)` |
| primary | `oklch(.55 .19 255)` | `#5e9fe8` |
| full-access ink | `#e46620` | `#e46620` |
| launcher | `#f2f3f3` | `#1f1f1f` |
| dock tab active | `#262626` | `#262626` |
| dock rule | `#ededed` | `rgba(255,255,255,.10)` |
| close hover | `#c42b1c` | `#c42b1c` |

Typography: Segoe UI on Windows; 19 settings titles, 16 chat prose, 14 controls
and chips, 13 row labels, 12 sidebar rows and captions, 11 descriptions,
10 micro. Chat prose line height 1.625; Markdown uses 16 px with Consolas code.

Radii: 6 chips, 8 buttons/inputs, 10 settings rows, 12 bubbles, 14 popovers,
16 cards, 18 composer, 999 pills.

---

## 7. State and redraw

- App state lives on `*App`; views read it directly and call methods on click.
- Goroutines never mutate view state directly: `dispatch` routes through
  `Window.Update` (or calls directly in tests).
- The chat subscription writes the newest projection and live state into
  `chatFrames` and posts one keyed apply per frame. A batch that carries no
  session event (a token) does not take a projection snapshot; only events do,
  so a token stream stays at the frame rate instead of the token rate.
- The transcript list is mounted once. Its rows come from a memo the list
  follows, so a token diffs rows and remakes only the live one; the live row's
  Markdown source is a binding, which parses the appended text instead of the
  whole reply. Committed rows keep their elements and measured heights.
- `LiveState` is the step still streaming: the loop empties it when the step's
  message is committed, and the view also cuts this turn's committed text and
  reasoning from the front of the live string, so a finished step never shows
  twice.
- Lists keep stable keys so selection, scroll and text state follow items as
  rows are added or removed.

---

## 8. Known differences

- Text is rasterized by MyGo/DirectWrite rather than Chromium; line breaking
  can differ by a fraction of a pixel.
- The mascot is a static Native UI drawing rather than the original animated
  Emotion Ball runtime.
- The right dock's browser is a MyGo `WebView`, not an embedded Chromium
  session with DevTools; the terminal runs one command at a time rather than a
  PTY. Chinese terminal output is decoded from the OEM code page on Windows.
- The reference screenshots show a resized 360 DIP sidebar; the source default
  is 280 and this rewrite uses 280.
- The file tree hides `.git` and does not yet parse `.gitignore`; filtering
  searches the directories loaded so far.
