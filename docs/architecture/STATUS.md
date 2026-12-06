# Refactor status against v2

The plan is `D:\重构方案\项目重构方案v2.md`. This file tracks phases honestly: a
phase is done only when its plan §10 completion criterion is met and verified.

## P0 — foundation

Done:

- Directory skeleton, `cmd/poietica`, single-instance lock, data layout.
- `kit`: id, errs, clock, syncx, fsx, jsonx.
- `base`: db (WAL/FULL, per-module migrations, backup, downgrade guard), blob
  (CAS, refs, GC), bus (bounded, coalesce, lagged), setting (scopes, restricted
  keys, workspace trust/confirmations), secret (keychain, encrypted large
  values, explicit fallback, env override, redaction), proc (process tree,
  env sanitization, Windows decoding), paths, logx (rotation, redaction).
- Profile API keys move from SQLite into the credential store at startup and
  are resolved per request by the agent.

Verified by unit tests for every package and by `app/secrets_test.go`.

## P1 — design system

Done: `ui/token`, `ui/theme` (JSON themes, derivation, overrides, contrast
repair, accessibility transforms, Resolved cache, scope stack), built-in
`assets/themes/poietica.json` reproducing the existing light/dark values,
`ui/icon`, `ui/comp`, `ui/pattern`, `ui/gallery`.

Not done: the running app still draws with `internal/app/design.go`'s palette
and `p*` helpers. The completion criterion ("new components cover the existing
`p*` helpers, visuals unchanged") is therefore **not met**; the switch happens
with the P4 shell/feature migration. The component gallery is not yet a dev
route in the app.

## P2 — shell and contracts

Done: `contract` (thread/workspace/model/usage, slot table, context keys),
`workbench/dispatch`, `workbench/slot`, `workbench/command`, `workbench/route`,
`workbench/shell`, `workbench/settingsui`.

Not done: the shell library is tested standalone; the app still renders its old
shell. The plan's criterion "the shell does not import any feature" holds for
the package, but the wiring lands in P4.

## P3 — agent

Done: v2 event vocabulary and payloads, interaction contracts, store ports and
memory implementation, tool Plan/Run and naming, policy with structured targets
and shell parsing, hooks, OpenAI-compatible and Anthropic adapters with opaque
blocks, the four-phase executor, prompt assembly and compaction, change
tracking, the session actor with recovery/fork/subscriptions, the turn loop,
builtin read/write/edit/shell/glob/grep tools, and the `Runtime` facade. Every
package has tests; the runtime runs end to end with fake providers.

Not done:

- Instruction/memory prompt sources (skills now come from
  `features/integrations` through `prompt.SkillSource`).
- ask/plan/task/todo/skill/memory/web builtin tools.
- Per-provider rate limits and schema-dialect conversion.
- Compaction using a `compact` role model (the loop accepts a summarizer
  callback but nothing supplies the model yet).
- Subagents on the new runtime (`task` tool, child sessions), MCP (moved to P5
  by the plan).

The plan's completion criterion ("agent imports neither store nor mygo; golden
trajectory and crash-injection tests pass") is partially met: the new packages
import no mygo, no SQL, and no base. Golden trajectories and crash injection
are not written; recovery is tested directly.

## P4 — feature slices

Done (teardown); the P1 palette switch and the WorkBuddy bundled move remain:

- `features/conversation`: module contract (`Name`/`Migrations`/`Contribute`/
  `Start`/`Stop`), thread table and CRUD, event log / snapshot / draft
  migrations, SQLite implementations of `store.EventLog`,
  `store.SnapshotStore` and `store.DraftStore`, `StartThread`/`Submit`/
  `Session`/`Rename`/`Delete`, the broker-backed `Interactor`, and interrupted
  thread marking on start.
- `features/conversation/view`: timeline (user bubbles, Markdown text,
  reasoning, tool cards with results, merged live streaming), composer with
  send/stop, approval and question cards above the composer, and the new-chat
  home. Tested with `ui.NewTester`.
- `features/models`: profiles and role mapping in `model_profiles` /
  `model_roles`, capabilities and pricing, credential references (`secret://
  model/<id>`) with a default editable profile on a fresh database, the
  provider factory that builds OpenAI-compatible and Anthropic adapters, and
  the composer slot contribution (`models.picker`). Selecting a profile makes
  it the main role; an idle open thread is reopened so its next turn uses it.
  Tested with a real SQLite database, an in-memory keychain and the picker
  component.
- `features/automation`: `automation_jobs` with interval or daily schedules,
  enable/disable, run counters and a 30-second scheduler. A run calls
  `contract.ThreadStarter.StartThread` with `OriginAutomation`, the job's
  permission mode and `Headless: true`; conversation stores mode/headless on
  the thread and the app gives those sessions the headless interactor, so
  approvals deny instead of blocking. `/automations` now renders the new list
  and editor (create/edit/run/delete/toggle). Tested with a fake starter, a
  fake clock and the app page.
- `features/workspace`: `workspaces` table with trust state, symlink-safe
  file tree and previews, Git status/diff, and a non-interactive command
  runner that refuses untrusted folders. The `/workspace`, `/review` and
  `/terminal` routes now render the new file/review/terminal panes (tree +
  preview, changed-file list + diff, command output + input) with a trust
  banner. Tested with real directories, a git repository and command
  execution.
- `features/integrations`: the management surface for extensions. Plugins are
  listed through a headless `PluginSource` port (empty until the P5 WASM host),
  with enable/disable, reload, reload-all, official settings and permissions.
  MCP servers live in `integration_mcp_servers` with validated
  `[a-z0-9-]{1,24}` names, args/env JSON, enable state and live status from the
  runtime. Skills are discovered from `<data>/skills` and the workspace's
  `.zcode`, `.claude`, `.agents` and `.poietica` roots, support `SKILL.md`
  folders and flat Markdown, persist per-path enable state in
  `integration_skill_state`, and feed the new runtime's system prompt through
  `prompt.SkillSource`. Subagents are discovered from the built-ins plus user
  and workspace Markdown definitions (frontmatter name/description/model/mode/
  tools/max_steps/read_only/background). `/settings/plugins`,
  `/settings/skills`, `/settings/mcp`, `/settings/subagents` and the
  standalone `/plugins` page now render this module; the old plugin/skills/MCP
  pages and the skill-document dock are gone. Tested with SQLite, temporary
  skill/agent trees, a fake plugin source and the app pages.
- `features/preferences`: declares this build's settings in `base/setting`
  (appearance mode/contrast/follow-accent, default workspace, delete
  confirmation, notifications, archived visibility), generates the pages with
  `workbench/settingsui`, and adds a custom appearance page with live light/dark
  previews and an about page. `/settings/general`, `/settings/appearance`,
  `/settings/advanced`, `/settings/about`, `/settings/agent`, `/settings/memory`,
  `/settings/persona`, `/settings/capabilities` and `/settings/storage` render
  this module; the appearance values feed the theme resolver and the native
  appearance, the workspace default feeds new chats, and delete / notification /
  archived preferences are read by the app.
- `features/usage`: `usage_records` keyed by (thread, turn), fed by
  `contract.TurnFinished` (conversation publishes it for every ended turn) and
  backfilled from the event log; prices come from
  the models module through a consumer-defined `PriceSource`. The `usage` page
  is now the new module's page (totals, daily table, model table, cost) and the
  sidebar footer carries today's token badge; the module also contributes
  `usage.today` to `shell.statusbar.item`. Tested with SQLite, a live bus and
  `ui.NewTester`.
- The running app now opens the conversation module and the new
  `agent.Runtime`: `/chat` is the default new-thread page (sidebar and
  `Cmd+N`), sending starts a thread whose events, snapshots and drafts live in
  the new tables, projections stream into the view through a subscription and
  the frame dispatcher, and approvals are answered through the app's broker.
  A provider override keeps the integration test credential-free.

All seven planned feature slices now exist, and the P4 teardown is done:

- The old transcript, `/threads/{id}` page, dock, plugin-panel renderer and the
  remaining settings pages were removed from `App`. `/threads/{id}` now renders
  the conversation module. There is no compatibility path and no data
  migration: the app writes only the new tables (`threads`, `session_events`,
  `session_snapshots`, `session_drafts`, `settings`, `model_profiles`,
  `model_roles`, `usage_records`, `automation_jobs`, `workspaces`,
  `integration_*`, `workbuddy_state`).
- `internal/agent`'s legacy engine, `internal/store`, `internal/domain`,
  `internal/tools` and the goja host `internal/plugins` are deleted. The agent
  tree now contains only the v2 runtime packages and the facade.
- Settings split: providers/roles render from `features/models`; agent, memory,
  persona, capabilities and storage render from `features/preferences`;
  plugins/skills/MCP/subagents from `features/integrations`; archived threads
  from the conversation module. The WorkBuddy service was refactored onto
  `base/db` and remains the one official extension whose page still lives in
  the app until P5 moves it to `bundled/workbuddy`.
- The archcheck baseline shrank from 51 to 17, all workbuddy package globals
  (`nowMillis`, regex/static tables, the extras store). No app or feature
  violations remain, and stale entries were pruned.

`App` is now the composition root and shell (window, sidebar, routes, theme
scope, per-feature view state); it no longer owns the legacy store, engine,
thread transcript or plugin host. The running shell still uses the P1 palette
helpers in `design.go`; replacing them with `ui/comp`/`ui/theme` is the last
P1/P4 UI task. Locales are still absent.

## P5 — extensions

Not started. `plugin/{manifest,host,wasm,mcp,grant,view}`, `sdk/`,
`examples/plugins/`, `bundled/workbuddy` and the WASM runtime are absent. The
goja host and its plugin panels were removed in P4, so the plugin settings page
is empty until this phase lands.

## Gates

- `go vet ./...`: green.
- `go test ./...`: green.
- `go run ./scripts/archcheck`: green with 17 baselined violations, all
  workbuddy package globals.
- `-race` for kit/base/agent: runs in CI on Linux; the local Windows toolchain
  cannot link race binaries (mingw lseek failure), so it is not verified here.
- Three-platform `go build`: covered by CI; local builds are Windows-only.
- Locales coverage gate: not applicable yet (`internal/locales` absent).

## What to do next, in order

1. Move the WorkBuddy page/service to `bundled/workbuddy`, switch the shell to
   the design-system components/theme, and clear the last 17 workbuddy
   global-var baseline entries.
2. Finish P3 leftovers (instruction/memory prompt sources, more tools, subagents
   on the new runtime, rate limits).
3. Build `internal/locales` and move user-visible strings into it.
4. P5: manifest/host/wasm/mcp/grant/view, sdk, examples, bundled WorkBuddy.
5. Delete `scripts/archcheck/baseline.json` and run `-strict`; add golden
   trajectory and crash-injection suites; enable the locale coverage gate.
