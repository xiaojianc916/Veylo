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
`assets/themes/poietica.json`, `ui/icon`, `ui/comp`, `ui/pattern`, `ui/gallery`.

The running shell now resolves the theme once per frame
(`Resolver.BeginResolved`), sets the native theme, opens the token scope, and
draws every shell surface from `theme.T`: title bar, sidebar, settings
navigation and pages, archived page, usage badge and the WorkBuddy page.
`internal/app/design.go` and its `palette`/`p*` helpers are deleted; the few
remaining shell controls live in `internal/app/shell_ui.go` and use tokens plus
`workbench/shell/metrics.go` for layout constants. Light and dark screenshots
were checked through `ui.NewTester`; the visual values are the theme's.

Not done: the component gallery is not yet a dev route in the app.

## P2 — shell and contracts

Done: `contract` (thread/workspace/model/usage, slot table, context keys),
`workbench/dispatch`, `workbench/slot`, `workbench/command`, `workbench/route`,
`workbench/shell`, `workbench/settingsui`.

Not done: the shell library is tested standalone; the app still builds its own
frame (now token-based) instead of adopting `workbench/shell` and its slot
regions. The plan's criterion "the shell does not import any feature" holds for
the package, but the app wiring is still pending.

## P3 — agent

Done: v2 event vocabulary and payloads, interaction contracts, store ports and
memory implementation, tool Plan/Run and naming, policy with structured targets
and shell parsing, hooks, OpenAI-compatible and Anthropic adapters with opaque
blocks, the four-phase executor, prompt assembly and compaction, change
tracking, the session actor with recovery/fork/subscriptions, the turn loop,
builtin read/write/edit/shell/glob/grep/web/skill/memory/task/ask_user/
submit_plan/todo tools, and the `Runtime` facade. Every package has tests; the
runtime runs end to end with fake providers.

New in this pass:

- Instruction and memory prompt sources are wired through
  `prompt.StaticSource`: `features/integrations` supplies project `AGENTS.md`,
  the user and project `MEMORY.md` indexes, and the subagent catalog, capped
  per block.
- The `memory` tool reads and writes user (`<data>/memory`) and project
  (`.poietica/memory`) notes and rebuilds the `MEMORY.md` index after a write.
- The `skill` tool loads an enabled skill body on demand through
  `tool.SkillLoader`; only the catalog was in the prompt before.
- The `task` tool spawns a child session through `tool.Spawner`; the app
  implements the spawner with the subagent definition's system prompt, model
  role, mode, step limit and tool filter, and the child's approvals reuse the
  parent thread's interactor. Children cannot spawn children.
- `ask_user` and `submit_plan` are tools whose interactions are persisted as
  `interaction.requested` / `interaction.resolved` by the loop; the conversation
  view renders question options and plan approve/reject cards.
- The `todo` tool writes the complete list; the session projection keeps it,
  snapshots persist it (`ProjectionVersion` 2), and the loop restates open items
  as a dynamic reminder.
- `web_fetch` declares a network effect and host target, accepts only http(s)
  and text responses, and caps the body.
- Summary compaction now uses the `compact` role model through
  `App.summarizeHistory`, falling back to `main` when the role is unset.
- `TestGoldenTurn` compares the normalized durable event trajectory of a
  write-tool turn against `internal/agent/testdata/golden_turn.txt` (update with
  `GOLDEN_UPDATE=1` and read the diff).
- `TestCrashInjection` runs the turn in a child process, kills it after every
  append batch, reopens the same file-backed log, and asserts the three
  recovery invariants: every tool call has a result, no call starts twice, and
  every turn has `turn.ended`.
- `turn.started` now records the default model and the frozen tool-set digest
  (previously both were empty).
- Each model profile has one shared `llm.Limiter` (token bucket, concurrent
  stream cap and a 429 cooldown); the models module wraps every provider in
  `llm.Limited`, so all sessions using a profile share the budget.
- `llm.ConvertSchema` implements `Caps.SchemaDialect`: the default, `openai`
  and `anthropic` dialects pass through, while `conservative` keeps the common
  function-calling subset, drops annotations and rejects constructs it cannot
  express. The runtime filters a model's tool set through it, reports each
  dropped tool through `Deps.Diagnostic`, and the chat view shows a
  non-fatal "部分工具不可用" banner. The model form can select the dialect.
- `task` supports `background: true`: the tool returns immediately, the child
  runs outside the parent turn, and its report arrives as a `message.reminder`.
  Foreground children emit `subagent.finished` when they settle; both record
  `subagent.spawned` with the task call ID.
- Startup recovery scans `subagent.spawned` / `subagent.finished`, reopens each
  unfinished child with the actor's normal recovery, records
  `subagent.finished{interrupted}`, and is idempotent. Parent recovery attaches
  the child's newest assistant text as a partial report for the interrupted
  `task` call.

Not done:

- MCP (moved to P5 by the plan).

The plan's completion criterion ("agent imports neither store nor mygo; golden
trajectory and crash-injection tests pass") now holds for the agent library:
the import rule holds, and both suites pass.

## Locales (plan §3.11)

Started: `mygo.json` declares `internal/locales` with `en` as the source;
`en.json` and `zh-Hans.json` hold 40 messages and `mygo generate` writes
`catalog_gen.go`. The shell chrome, sidebar, settings navigation and the
conversation home/composer/cards read `locales.Wb*` / `locales.Conv*`; tests
pin `zh-Hans` so existing copy assertions stay meaningful. `archcheck` allows
the generated catalog's import of mygo's own `locales/zh-Hans`.

Remaining: move the feature pages, bundled WorkBuddy, design-system strings
(`ds`) and `workbench/shell` copy into the catalog, then make the coverage
gate part of CI.

## P4 — feature slices

Done (teardown). The P1 palette switch and the WorkBuddy bundled move are also done:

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
  from the conversation module. WorkBuddy is now `internal/bundled/workbuddy`
  (module contract, token-based page, dialogs and model registration); the app
  reaches it only through `internal/app/bundled.go`.
- The archcheck baseline is deleted. The 17 workbuddy globals were removed
  (regex/schema tables became functions, `siteAPI` became the client's base URL,
  `extras`/`nowMillis`/`beijing` became instance state or functions), and
  `archcheck -strict` is green.

`App` is now the composition root and shell (window, sidebar, routes, theme
scope, per-feature view state); it no longer owns the legacy store, engine,
thread transcript or plugin host. Locales have started; the remaining pages
are still hardcoded.

## P5 — extensions

Not started except the bundled WorkBuddy move. `plugin/{manifest,host,wasm,mcp,
grant,view}`, `sdk/`, `examples/plugins/` and the WASM runtime are absent. The
goja host and its plugin panels were removed in P4, so the plugin settings page
is empty until this phase lands.

## Gates

- `go vet ./...`: green.
- `go test ./...`: green.
- `go run ./scripts/archcheck -strict`: green with no baseline file.
- `-race` for kit/base/agent: runs in CI on Linux; the local Windows toolchain
  cannot link race binaries (mingw lseek failure), so it is not verified here.
- Three-platform `go build`: covered by CI; local builds are Windows-only.
- `go tool mygo i18n check`: green (40 messages, en source, zh-Hans). The
  coverage gate is not yet wired to every package.

## What to do next, in order

1. Continue the locale migration: feature pages, bundled WorkBuddy, `ds`
   strings and `workbench/shell`; then enable the coverage gate.
2. P5: manifest/host/wasm/mcp/grant/view, sdk, examples.
3. Adopt `workbench/shell` and its slot regions in the app, and add the
   component gallery as a dev route.
