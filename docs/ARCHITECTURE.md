# Veylo 1.0 architecture

Veylo is a single-process Go application built on
[MyGo](https://github.com/egoist/mygo). Its agent runtime, **Veylo**, lives in
`internal/agent`. The application runs as one process: no Electron or renderer
split, no micro-kernels, no build-time feature-package assembly.

The rewrite keeps the product idea — a local, agent-first desktop workbench —
and rebuilds it on MyGo's Native UI: one Go binary, one process, interfaces
drawn by MyGo itself, and a runtime plugin system instead of build-time code
assembly.

---

## 1. What changed, and why

| Concern | Legacy application | This rewrite |
| --- | --- | --- |
| Runtime | Electron UI + Node host + Bun core, three processes | One Go process; MyGo owns the window, GPU rendering and desktop integration |
| UI | React 19 + Tailwind + design-system tokens | `ui` package: Go view functions of app state, MyGo widgets and theme |
| Transport | JSON-RPC over Electron IPC + stdio framing | In-process Go interfaces and channels; no serialization boundary |
| Composition | Feature packages assembled at build time by generated manifests | Small explicit `app` composition root plus a **runtime plugin system** for extensions |
| Agent engine | Bundled JavaScript agent behind a runtime-protocol port | A Go agent loop over provider-neutral HTTP adapters (OpenAI-compatible, Anthropic, offline demo) and a tool registry |
| Persistence | SQLite, per-agent session files | SQLite for all app facts (threads, messages, runs, approvals, usage, plugin state) |
| Extension model | Skills / plugins / MCP wired into build-time feature packages | Drop-in JavaScript plugins loaded at runtime (goja), permissioned, hot-reloadable, with tools, commands, events and declarative panels |
| Architecture | Layered monorepo with depcruise/assembly gates | Layered Go packages with a one-way dependency graph and `go vet` / tests |

The redesign is intentional: a Native UI app gains nothing from IPC framing or
renderer/main separation, and a compiled monorepo gains nothing from generated
assembly manifests. The product behaviors worth keeping — threads, streaming
timelines, approvals, queueing, review, usage — survive as plain behaviour, not as
copied module boundaries.

---

## 2. Process and data flow

```
┌──────────────────────── Veylo (single Go process) ────────────────────────┐
│                                                                              │
│  ui (Native UI views)                                                        │
│    shell · sidebar · timeline · composer · settings · right dock · plugins   │
│        │ state reads / actions                                                │
│        ▼                                                                      │
│  app (application state + composition root)                                  │
│    router · window redraw · queue · settings · plugin panels                 │
│        │                                                                      │
│        ├──────────────► agent (runs, providers, approvals, live snapshots)   │
│        │                     │                                               │
│        │                     ├──► tools (read/write/edit/search/shell)       │
│        │                     └──► providers (OpenAI-compatible, Anthropic,   │
│        │                                          demo)                       │
│        │                                                                      │
│        ├──────────────► plugins (goja runtime, manifests, permissions)       │
│        │                     └── host API: threads, storage, tools, commands,│
│        │                                   events, declarative panels         │
│        │                                                                      │
│        └──────────────► store (SQLite, migrations, repositories)             │
│                                                                              │
│  MyGo: window, menus, dialogs, clipboard, file watching, GPU renderer        │
└──────────────────────────────────────────────────────────────────────────────┘
```

A streaming reply never crosses a serialization boundary. The agent mutates a
live run snapshot; the app asks the window to rebuild; the timeline reads the
snapshot and streams Markdown through `markdown.Stream`. Completed messages are
persisted by the store.

### Data ownership

- **SQLite** owns durable facts: threads, messages, runs, approvals, usage,
  provider profiles, key/value settings, per-plugin state.
- **Agent memory** owns only the in-flight run: partial text, pending tool
  calls, the approval wait, cancellation.
- **Plugin VMs** own only plugin-local globals; durable plugin data goes
  through `host.storage`.
- **Config** is a single `config.json` in the app data directory for bootstrap
  settings; user-facing settings are in the database.

---

## 3. Packages (one-way dependencies)

```
main.go
  └─ internal/app
       ├─ internal/app        (Native UI: shell, home, conversation, dock,
       │                       settings, plugins, tools pages, design tokens)
       ├─ internal/agent
       │    ├─ internal/agent/providers
       │    ├─ internal/tools
       │    └─ internal/domain
       ├─ internal/plugins
       │    ├─ internal/agent (tool registration port)
       │    └─ internal/domain
       ├─ internal/store
       │    └─ internal/domain
       └─ internal/platform
```

- `internal/domain` — entities and invariants. No dependencies.
- `internal/store` — SQLite repositories and migrations. Depends on `domain`.
- `internal/tools` — built-in agent tools and path sandboxing. Depends on
  `domain` and `platform`.
- `internal/agent/providers` — HTTP/SSE provider adapters. Depends on
  `domain`.
- `internal/agent` — run lifecycle, approvals, queue, live snapshots, tool
  dispatch. Depends on `store`, `tools`, `providers`, `domain`.
- `internal/plugins` — manifest discovery, goja runtime, host API, declarative
  panel schema. Depends on `domain`, `store` and narrow ports for agent/app
  actions.
- `internal/app` — composition root, navigation, settings, window lifecycle,
  and the Native UI; it wires everything else. Nothing depends on it. View
  code is split by surface (`view.go`, `dock.go`, `settings.go`,
  `plugins_view.go`, `tools_pages.go`, `automations.go`) and shares one design
  token table (`design.go`). There is no generic `internal/ui` layer yet: MyGo's
  widgets are the component library, and the composition helpers in
  `design.go` are the only reusable visual layer.

There are no build-time generated assembly files. Wiring is visible in
`internal/app/app.go`.

### 3.1 Persistence and migrations

One SQLite file (`<data>/veylo.db`, WAL, foreign keys on, one connection)
owns every durable fact. `store.Open` applies numbered migrations in order and
records the version in `PRAGMA user_version`:

| Version | Schema |
| --- | --- |
| 1 | `threads`, `messages`, `profiles`, `runs`, `approvals`, `usage`, `settings`, `plugin_state`, `plugin_records` |
| 2 | `automations` |
| 3 | `threads.side` + `threads_side` index (dock-local side conversations) |

| Table | Key columns | Invariants |
| --- | --- | --- |
| `threads` | `id`, `workspace`, `profile_id`, `approval_mode`, `mode`, `pinned`, `archived`, `side`, `parent_id`, `updated_at` | `side = 1` rows never enter a normal listing; side rows are deleted with their `parent_id`; fork copies messages and leaves the source untouched |
| `messages` | `thread_id`, `seq`, `role`, `parts` (JSON), `status`, `model`, token counts | `seq` is unique per thread and monotonic; parts carry text, reasoning, tool calls, tool results and errors |
| `runs` | `thread_id`, `status`, `steps`, tokens, `started_at`, `ended_at` | one row per user turn; the last completed run supplies the turn duration |
| `approvals` | `thread_id`, `tool_call_id`, `tool_name`, `safety`, `status` | a pending row is the UI's live request; resolution writes `approved`/`denied`/`expired` |
| `usage` | `thread_id`, `run_id`, `profile_id`, `model`, tokens | append-only; the usage page aggregates 30 days |
| `profiles` | `kind`, `base_url`, `model`, `api_key`, `max_tokens`, `temperature` | exactly one active profile is the default for new threads |
| `settings` | `key`, `value` | user-facing preferences and agent limits; bootstrap config stays in `config.json` |
| `plugin_state` / `plugin_records` | `plugin_id`, `key` / `enabled` | plugin key/value survives reloads; records hold enablement |
| `automations` | schedule, prompt, workspace, profile, next run | the scheduler claims due rows and creates a thread per run |

Repositories take and return `domain` structs; no SQL leaks into `app` or
`agent`. A write that spans tables (append message + update thread summary,
fork, delete side threads) runs in one transaction.

---

## 4. Runtime plugin system

This is the main architectural answer to "plugins as a runtime concern".

### Lifecycle

1. At startup the app ensures `<data>/plugins/` exists and seeds it with the
   bundled example plugins (embedded in the binary, copied once per version).
2. `plugins.Manager` scans each subdirectory for `plugin.json` + its `entry`
   script.
3. Each enabled plugin gets its own `goja.Runtime` (no Node, no filesystem, no
   network unless exposed by the host).
4. Plugins register contributions through `host.*` during evaluation.
5. The manager merges contributions into the app: agent tools, command-palette
   commands, event hooks and declarative panels.
6. Reloading creates a fresh VM and re-registers contributions. A file watcher
   (polling) reloads changed plugins without restarting the app.

### Contributions

| Contribution | Host API | Where it appears |
| --- | --- | --- |
| Agent tool | `host.tools.register(spec, fn)` | Tool registry used by every run, subject to approval policy |
| Command | `host.commands.register(id, title, fn)` | Command palette and the plugin's page |
| Event hook | `host.events.on(name, fn)` | `thread.created`, `message.user`, `message.assistant`, `run.completed` |
| Panel | `host.ui.panel(id, title, render)` | Sidebar "Plugins" section and `/plugins/panel/{id}` |
| Storage | `host.storage.get/set` | Per-plugin key/value table in SQLite |
| Thread access | `host.threads.*` | Read-only by default; creation/sending needs permissions |

### Permissions

`plugin.json` declares permissions; the manager refuses APIs not granted:

```json
{
  "id": "thread-stats",
  "name": "Thread Stats",
  "version": "1.0.0",
  "entry": "main.js",
  "permissions": ["threads:read", "ui:panel", "storage"]
}
```

Scripts cannot `require`, spawn processes or inspect the host beyond the
`host` object. Every invocation is time-limited through goja interrupts.

### Declarative panels

Native UI views are Go functions, so runtime plugins cannot ship Go. Instead a
panel's `render` returns a small UI tree interpreted by the host
(`column`, `row`, `text`, `heading`, `muted`, `button`, `primary_button`,
`input`, `code`, `divider`, `spacer`, `badge`, `progress`). Inputs are kept by
the host and passed to actions, so panels are interactive without compiling
code. This keeps the plugin surface honest: plugins extend content and
workflows, not arbitrary Go rendering.

---

## 5. Agent runtime (ZCode-inspired)

See `docs/AGENT.md` for the runtime overview and `docs/AGENT-ARCHITECTURE.md`
for the full design: event sourcing, turn state machine, tool scheduling,
permission broker, context sections, compaction, subagents, hooks, MCP,
skills, memory, background tasks, and the ZCode mapping.

The agent core follows [ZCode](https://github.com/zai-org/ZCode)'s query loop
and permission model, reimplemented in Go instead of TypeScript:

- **Provider-neutral streaming.** Adapters emit typed events (text, reasoning,
  tool-call deltas, usage, done, error). OpenAI-compatible covers OpenAI,
  DeepSeek, OpenRouter and Ollama; the Anthropic adapter covers the Messages
  API; the demo adapter makes a fresh install usable offline. Transient HTTP
  429/5xx and network failures are retried before any content arrives.
- **Tool contract, not tool names.** Every tool declares `readOnly`,
  `destructive` (optionally computed from its arguments), `sideEffect`
  (`none`/`session`/`workspace`/`system`), `permission`, `risk`, `alwaysAsk`,
  `maxOutput` and `timeout`. The permission service reads these declarations;
  it never hard-codes tool names.
- **Five collaboration postures**, matching ZCode:
  - `plan` — read-only, non-destructive tools only; mutations are denied;
  - `build` — reads free, side effects ask;
  - `edit` — workspace edits free, other side effects ask;
  - `yolo` — ordinary tools free;
  - `guarded` — ordinary tools free, destructive invocations ask.
  The system prompt and approval UI use the same posture.
- **Query loop without a tool-call stop.** The loop continues while the model
  asks for tools or a steer message is pending. Safety limits are explicit:
  user cancellation, denied approvals, tool timeouts, provider retry limits,
  context compaction, and an optional round limit (default unlimited).
- **Context budget and compaction.** Before each request the conversation is
  estimated; oversized contexts first degrade old tool results to placeholders
  (microcompact), then drop the oldest complete turns, always leaving a
  tool-call chain intact. `AGENTS.md` in the workspace is included in the
  system prompt, as ZCode does.
- **Steer vs follow-up.** Sending while a run is active can either inject the
  message into the current turn (`steer`, consumed at the next provider round)
  or queue it for the next turn (`follow-up`). Both are stored immediately;
  the UI shows the queue depth and an Interject toggle.
- **Approvals.** A decision of `ask` creates an approval row and a live pending
  request; the UI resolves it with Allow/Deny. Denials produce a model-visible
  tool error and the run continues.
- **Hooks.** PreToolUse/PostToolUse hooks are runtime plugin events. A
  PreToolUse hook may deny with a reason or rewrite the arguments; the engine
  applies it before permission checks, as ZCode does.
- **Subagents.** `agent_task` runs a read-only nested query loop with the
  read-only tool subset, returns a concise report, cannot recurse, and records
  its own token usage.
- **Artifacts.** Oversized tool results are written under
  `<data>/artifacts/<call>.txt`; the model and UI see a bounded preview plus the
  path.
- **Live snapshot.** `Engine.Snapshot(threadID)` exposes the streaming
  assistant message, pending approval, usage and status; the UI falls back to
  SQLite after completion.

---

## 6. Native UI composition (Veylo visual parity)

See `docs/UI.md` for the shell, right dock, home, conversation and settings
composition, and `docs/UI-PARITY.md` for the source-to-rewrite token map.

The rewrite keeps Veylo's appearance rather than adopting MyGo's default
look:

- **Shell geometry**: 36 DIP chrome, 280 DIP sidebar on `#f3f3f3` (`#202020`
  dark), and the main content as a floating card with a 16 DIP corner and an
  8 DIP gap on the right and bottom. Window controls are drawn by the view in
  46×36 DIP buttons; the native title bar is hidden.
- **Tokens**: `internal/app/design.go` resolves Veylo's
  `packages/design-system/src/tokens` (light.css, dark.css, assistant.css) into
  one palette: backgrounds, chrome, sidebar accent, dividers, text, primary,
  destructive, selection, scrollbars, radii and shadows. `veyloTheme` maps
  them onto MyGo's `ui.Theme`; components use the palette directly where MyGo
  has no matching semantic slot.
- **Typography**: Segoe UI/Inter at 14 px for controls, 14 px / 1.75 for chat
  prose, 12 px sidebar rows, 11 px captions. Markdown uses the same 14 px body
  and Veylo's link/code-block colors.
- **Components**: 32 DIP controls, 28 DIP chips and icon buttons, 8/12/16 DIP
  radii, 1 px hairline frames, Veylo's sidebar accent selection, 32 DIP
  thread rows, 1152 px content column, 576 px user bubbles, and the blue
  Emotion-Ball mascot on the entry page.
- **Navigation and copy**: 新建对话 / 插件 / 自动化 in a 280 DIP sidebar;
  the workspace and code review pages stay reachable from the terminal page's
  tabs and the auxiliary dock, not from the sidebar;
  the conversation header is a left-aligned title menu plus a right-hand
  panel control; the composer toolbar is ＋ / 批准方式 / 模型 / 发送, with a
  project + branch metadata strip below the entry composer. The visible
  product copy is Simplified Chinese, matching the reference screenshots.
- **Settings**: a settings-mode sidebar (返回 + grouped 12 px rows) and a
  720 DIP centered column of 19 px titles, 11 px group labels and grouped
  10-radius row surfaces with hairline dividers, per
  `packages/design-system/src/settings.css`.
- **Right auxiliary dock**: a 560 DIP card (320–800 resizable), a 40 DIP tab
  strip with 24 DIP tabs and the active surface fixed at `#262626`, a
  plus-menu of pane offers, a fullscreen toggle, and a centered launcher when
  no tab is open. Dock state is kept per thread, as the original keeps it per
  owner. Panes: 辅助对话, 文件, 文件预览, 审查, 终端, 浏览器, 子代理; Settings
  adds the settings-only 技能文档 pane. The list is in `docs/UI.md`;
  implementation is `internal/app/dock.go`.
- **Routes**: `/`, `/threads/{id}`, `/settings/{section}`, `/automations`,
  `/plugins`, `/plugins/panel/{plugin}/{panel}`, `/review`, `/usage`,
  `/terminal`. Settings swaps the sidebar into settings navigation, as the
  original does.
- The timeline is a `ui.List` with stable keys, `FollowEnd` and
  `FollowAnimation`; Markdown uses `markdown.Stream` while live and
  `markdown.View` afterwards.
- All app-state mutation from goroutines goes through `Window.Update` (or a
  direct dispatch in view tests).

---

## 7. Testing strategy

- `internal/store`: migrations, CRUD, ordering, search, fork, usage summaries.
- `internal/agent`: scripted fake provider + fake tool; asserts streaming,
  tool loop, approval wait/deny, cancellation, persistence, queueing.
- `internal/plugins`: loads real JS from a temp directory; asserts manifest
  validation, permissions, tool call, command call, panel tree conversion,
  storage isolation, reload and timeout.
- `internal/app`: `ui.NewTester` drives the real views with a temp store and a
  fake provider: create a thread, send a message, watch it stream, approve a
  tool, navigate settings/plugins, open the approval popover, and dispatch a
  due automation.
- `go vet ./...`, `go test ./...`, and a smoke build (`go build ./...`) are the
  admission gates.

---

## 8. Scope of this rewrite

Implemented end-to-end: Veylo-styled shell, threads, streaming chat,
Markdown, reasoning display, tool calls and approvals, five ZCode postures,
steer/follow-up queueing, stop, retry, fork, export, search, pin/archive/delete,
provider profiles, usage, scheduled automations, workspace review (git),
non-interactive command runner, runtime plugins
(tools/commands/events/panels/hooks), settings, and the right auxiliary dock
with files/preview/review/terminal/browser/side-chat/subagent panes, a
settings-only skill document pane, and plan/question interaction panels.

Not ported in this pass: Electron-specific surfaces (auto-update UI, PTY-backed
interactive terminal, bundled Python runtime, remote MCP client, OS credential
vault). Skills are the runtime plugin roster; the MCP settings page exists, but
remote servers still enter through the tool registry. These are product
features, not architectural requirements; the plugin host and the tool registry are
where they attach later.
