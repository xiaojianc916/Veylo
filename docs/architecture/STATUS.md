# Refactor status against v2

The plan is `D:\重构方案\项目重构方案v2.md`. This file tracks phases honestly: a
phase is done only when its plan §10 completion criterion is met and verified.

## P0 — foundation

Done:

- Directory skeleton, `cmd/veylo`, single-instance lock, data layout.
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
`assets/themes/veylo.json`, `ui/icon`, `ui/comp`, `ui/pattern`, `ui/gallery`.

The running shell now resolves the theme once per frame
(`Resolver.BeginResolved`), sets the native theme, opens the token scope, and
draws every shell surface from `theme.T`: title bar, sidebar, settings
navigation and pages, archived page, usage badge and the WorkBuddy page.
`internal/app/design.go` and its `palette`/`p*` helpers are deleted; the few
remaining shell controls live in `internal/app/shell_ui.go` and use tokens plus
`workbench/shell/metrics.go` for layout constants. Light and dark screenshots
were checked through `ui.NewTester`; the visual values are the theme's.

The component gallery is a development route at `/gallery` (`mygo.IsDev()`), so
every component can be checked against the design system in both appearances and
both text scales without leaving the app.

## P2 — shell and contracts

Done: `contract` (thread/workspace/model/usage, slot table, context keys),
`workbench/dispatch`, `workbench/slot`, `workbench/command`, `workbench/route`,
`workbench/shell`, `workbench/settingsui`.

The app runs on the shell. `internal/app/shell_regions.go` declares the slots
and registers what the app owns; `view` is now just the shell frame plus the
post-frame bookkeeping:

- `route.page`: one contribution per route, with prefix keys (`/chat/*`,
  `/settings/*`) and a `*` fallback. The app's route switch is gone.
- `settings.page`: preferences contributes its own pages; the app contributes
  providers/roles/plugins/skills/MCP/subagents/proxy/usage/archived. The
  settings navigation is built from these contributions, so the hardcoded
  section switch and nav table are deleted.
- `shell.sidebar.section` / `shell.sidebar.footer`: the conversation module
  contributes the thread sidebar (`conversation.sidebar`, `!settings.open`)
  and the app contributes the settings sidebar and the footer buttons.
- `shell.dock.panel`: conversation contributes the side-chat pane, workspace
  the file/review/terminal panes, `plugin/view` the panes plugins declare, and
  the app only the browser, which needs a window web view. The app's
  `dock.Model` list and launcher are gone; the shell's tab strip is the only
  dock chrome.
- Module ownership is tested where it lives: `conversation/contribute_test.go`
  and `workspace/contribute_test.go` check the module registers its regions
  with their When conditions without the app, and `plugin/view` checks its
  reconcile of plugin panes.
- The shell needed three fixes the app's adoption exposed: the body row was
  never a parent (sidebar and content stacked), the sidebar used `Fill` and so
  took the full width, and route keys had no prefix matching. All three have
  tests now.

The app now adopts `workbench/shell` and its slot regions (see P2 below): every
surface the plan lists as a slot is filled through the registry, and the app no
longer keeps a parallel page, dock or sidebar list.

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
  (`.veylo/memory`) notes and rebuilds the `MEMORY.md` index after a write.
- The `skill` tool loads an enabled skill body on demand through
  `tool.SkillLoader`; only the catalog was in the prompt before.
- The `task` tool spawns a child session through `tool.Spawner`; the app
  implements the spawner with the subagent definition's system prompt, model
  role, mode, step limit and tool filter, and the child's approvals reuse the
  parent thread's interactor. Children cannot spawn children. The child's mode
  is intersected with the parent's (`intersectMode`), so a plan-mode parent
  cannot spawn an auto-mode child and write through it.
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
  runs outside the parent turn, and its report arrives as a `subagent.report`
  event (structured, tainted, with footer and usage). A headless parent starts
  a turn to act on it. Foreground children emit `subagent.finished` when they
  settle; both record `subagent.spawned` with the task call ID.
- Startup recovery scans `subagent.spawned` / `subagent.finished`, reopens each
  unfinished child with the actor's normal recovery, records
  `subagent.finished{interrupted}`, and is idempotent. Parent recovery attaches
  the child's newest assistant text as a partial report for the interrupted
  `task` call.

MCP is now provided by `internal/plugin/mcp` (stdio and HTTP client, manager,
tool registration); the agent consumes its tools through the same registry as
the builtins, so permissions, hooks, timeouts and subagent policy apply
unchanged.

The plan's completion criterion ("agent imports neither store nor mygo; golden
trajectory and crash-injection tests pass") now holds for the agent library:
the import rule holds, and both suites pass.

A content pass on 2026-12-09 filled the tool and runtime depth against ZCode:
read/write/edit/apply-patch semantics, glob/grep modes, background shell with a
shared task registry, web fetch/search guards, todo/plan-mode/task-output tools,
environment/git/date prompt sections, output-token continuation, structured
compaction summaries, the full hook event set, skill suggestions, memory search,
Anthropic prompt caching and image parts through the blob store. The checklist
and the remaining incremental items live in `docs/AGENT-PARITY.md`.

A 2026-12-11 pass took the transferable parts of `egoist/oi` without replacing
the ZCode vocabulary: the cached prompt prefix is now byte-stable (git and date
move to the trailing dynamic block, static sources are read once per turn);
context estimates anchor on the provider's reported usage; compaction chooses a
token budget, carries the user's messages and touched files forward, and falls
back to a condensed transcript; oversized tool output spills to a readable file
instead of being lost; untrusted output is framed and credential stores are a
hard deny; the turn loop nudges empty replies, never runs cut-off calls, and
stops after four identical failures; the turn-1 tool surface is tiered; and
background subagent reports are typed events with footer, usage and an optional
`output_schema`. `docs/AGENT-PARITY.md` records the P-I checklist.

A 2026-12-12 pass took the transferable half of `can1357/oh-my-pi` for M1 and left the
event vocabulary alone: oversized tool output is stored as `local://<n>` and resolved
by read/grep (edit refuses it), compaction cuts only at whole tool units, the size-based
microcompaction is now `prompt.Prune` (token floor, protected tools, a cache-suffix
guard, superseded reads and tool-declared `Useless` results), and side model calls
(compaction) journal `model.usage` instead of disappearing from the usage page.
`docs/AGENT-PARITY.md` records the P-J checklist; M2 (session tree) is next.

M2's first step makes the session an append-only tree without touching the event
vocabulary's meaning: every entry carries `Parent` (zero is the session root), the
actor appends onto the current leaf, and `Navigate` moves the leaf with a single
`branch.moved` entry. Projection, recovery and fork follow the root-to-leaf path; an
abandoned branch stays in the log but is no longer what the model or the timeline
sees. `parent` is part of the base schema and `ProjectionVersion` is 6, with no data
migration or legacy read rule. A move can also summarize the branch it abandons
through the session's summarizer (`branch.summary`), and the timeline entry point is
the next step: `conv.message.action` is declared but `messageActions` in the view
renders nothing yet, so the branch action needs that loop finished first.

## Locales (plan §3.11)

`mygo.json` declares `internal/locales` with `en` as the source; `en.json` and
`zh-Hans.json` hold 606 messages and `mygo generate` writes `catalog_gen.go`.
The shell chrome, sidebar, settings navigation, conversation home/composer/
cards, the workspace file/review/terminal panes, the whole extension management
surface (`/plugins`, `/settings/skills`, `/settings/mcp`, `/settings/subagents`)
and the preference pages read `locales.Wb*` / `locales.Conv*` / `locales.Ws*` /
`locales.Integ*` / `locales.Pref*`; view tests pin `zh-Hans` so copy assertions
stay meaningful. `archcheck` allows the generated catalog's import of mygo's own
`locales/zh-Hans`, and `mygo i18n check` reports full coverage in both
languages.

Settings enums keep stable IDs as their stored value and localize only the
label: `setting.Definition.OptionLabels` lets the generator draw "跟随系统" for
`system` without changing what is stored, and the persona tone/language IDs
(`default`/`concise`/`detailed`, `zh-Hans`/`en`) are mapped to English prompt
text in the app, which is where model-facing prompts belong.

Every layer is migrated: `ui`, `workbench`, `plugin/view`, `features`, `app` and
`bundled/workbuddy` hold no Chinese copy in non-test code. The only Chinese
literals left are three regular expressions in `bundled/workbuddy/chat.go` that
match WorkBuddy's own responses; they are data, not copy.

WorkBuddy follows the plan's bundled rule (3.11): it carries its own
`locales/{en,zh-Hans}.json`, loaded with `i18n.NewCatalog` and independent of the
app's catalog, so the extension can leave the repository unchanged. The page
renders through `UI.text`/`textf`; the service stores message keys
(`wbMsgNeedSignIn` and friends) instead of sentences, and the page translates
them, so a language change does not rewrite stored accounts. Protocol-facing
errors (the OpenAI-compatible error bodies and proxied reasons) stay English,
and diagnostics moved to English log lines.

The coverage gate is now CI: `internal/locales/coverage_test.go` fails when the
shipping language lacks a message or its placeholders (mygo's own check only
warns), `bundled/workbuddy/i18n_test.go` does the same for the extension's
catalog, and the workflow runs strict archcheck, catalog freshness, `i18n
check`, the SDK's vet/tests/wasip1 build and the example build.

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
  `.zcode`, `.claude`, `.agents` and `.veylo` roots, support `SKILL.md`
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

Done. The plugin system exists end to end and the four example plugins build and
run through the real host and the real app wiring.

- `sdk/` is an independent module (`veylo/sdk`: `api`, `uischema`, `pdk`) and
  the only dependency a plugin author needs. The ABI is a handle-based JSON
  protocol over a wasip1 reactor module: `veylo_abi`, `veylo_init`,
  `veylo_alloc/free/data`, `veylo_host_result`, `veylo_invoke`, and one import
  per host function. Handles exist because a Go wasm slice's address does not
  keep it alive; the PDK holds every live buffer in a table, and the host never
  re-enters the plugin during a host call. Registration must happen in package
  initialization: a reactor module never runs `main`, and `veylo_init` fails a
  module that registered nothing, so the mistake is loud.
- `plugin/manifest` parses and validates `plugin.json` without executing code:
  identity, semver and engines, permissions (including a rejected `net:*`),
  tools, commands, slots, settings, skills/agents/themes globs and MCP servers.
  It validates a `When` expression through a compiler the host supplies, so the
  manifest gate and the slot registry agree on one grammar.
- `plugin/grant` stores consent per plugin and version in SQLite. An update that
  adds a permission is not run until the user approves; the management page
  shows the pending list with an approve action.
- `plugin/wasm` runs one wazero runtime per plugin (a trap or a deadline kills
  only that plugin), with the memory-page cap, a per-call deadline verified to
  abort an infinite Go loop, a disk compilation cache, and a typed
  `wasm.PluginError` that separates a plugin's own error from a crash.
- `plugin/host` discovers packages, activates wasm lazily on the first call,
  serializes every call through a three-priority worker mailbox (tool > panel >
  background), reconciles tools into the agent registry, and exposes commands,
  panels, hooks, settings and skill/agent/theme paths. Host functions are
  permission-checked per call (storage, secrets, workspace/plugin files,
  allow-listed HTTP with per-hop redirect checks, sessions, notify, panel
  invalidation, events). Three consecutive crashes disable a plugin; a polling
  watcher reloads a package whose files changed.
- `plugin/mcp` speaks JSON-RPC over stdio (supervised by `base/proc`, which now
  keeps stdin open for interactive children) and Streamable HTTP. It maps tools
  into the agent registry (`mcp/<server>/<tool>`), prompts to slash commands and
  resources to @ mentions, restarts crashed servers with a backoff, and answers
  server requests (`ping`, `elicitation/create`).
- MCP elicitation is an Interaction (6.7): while a tool call waits, the server's
  `elicitation/create` becomes a `core.ElicitationRequest` with fields derived
  from its schema, the conversation view draws an elicitation card (message,
  text/enum/boolean inputs, required-field validation), and the answer returns
  as `ElicitationResponse` with values coerced to the schema's types. Without an
  interactor the server gets a decline, the headless policy.
- `plugin/view` renders `uischema` with the design system and keeps panels as
  snapshots: the UI thread never runs plugin code, a stale result is dropped by
  generation, a slow render shows a progress bar over the old tree, and three
  failures pause the panel until Retry.
- `examples/plugins/` has four runnable examples and `scripts/buildplugins`
  builds them into a drop-in plugins directory: `example.greet` (Go: tool +
  command), `example.snippets` (Go: tool + kv storage + settings + dock panel),
  `example.rust` (Rust: tool + command + kv, built with
  `cargo --target wasm32-wasip1`) and `example.notes` (manifest only: skill,
  enum setting, theme). The host test builds them with the real script and
  calls each contribution, including the Rust tool, command and host call; the
  app test checks that the tool reaches the agent registry, the panel reaches
  the dock and the command reaches the palette.
- `sdk/rust` is the second PDK: the same handle-based ABI, host imports and
  `export_plugin!` macro, with JSON helpers that avoid a dependency so a plugin
  can build offline. It is verified by building and running `example.rust`
  through the host.
- The app is the composition root for all of it: `internal/app/plugins.go`
  constructs the host and the MCP manager, adapts them to the integrations
  module, adds plugin hooks to each session, forwards public agent events, and
  registers plugin commands. Plugin panels are ordinary dock panels, and the
  settings a manifest declares render on the plugins page through
  `workbench/settingsui`; changing one re-activates the plugins so the value
  applies.

Deviations from the plan, and why:

- The sandbox is wazero with a JSON ABI, not Extism's own ABI. The plan chose
  Extism on wazero for cross-language PDKs; this build ships a Go PDK only, so a
  small, fully tested protocol was less machinery than an Extism-compatible
  layer. `sdk/pdk` is the only place a second language would have to be ported.
- The Rust PDK and example exist; a JS PDK does not. A JS plugin needs a JS
  engine compiled into wasm (QuickJS or similar) and an official PDK build,
  which this repository cannot produce offline, so the language-neutral ABI is
  demonstrated by Go and Rust instead.
- The manifest's engine key is `veylo`, not the plan's `poietica`, because the
  product was renamed; there is no legacy key.
- Plugin settings live on the extension management page rather than in the
  shell's settings navigation. They move behind `settings.page` slots with the
  `workbench/shell` adoption, which is also where the settings nav learns about
  module-owned pages.

## Gates

- `go vet ./...`: green.
- `go test ./...`: green.
- `go tool mygo vet`: 0 findings (MyGo 1.0 signal rules: reads in a view body,
  element creation in handlers, writes outside handlers/bindings).
- UI tests assert the same rules at run time through `internal/ui/uitest`:
  `uitest.New` fails the test on `tt.Untracked()`, `tt.OwnedWrites()` or
  `tt.StaticEffects()`. All 22 UI test files (89 testers, none left on the raw
  `ui.NewTester`) are clean; injecting a stray
  `Get()` into a view body makes the assertion fail with its file and line.
- `go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...`: 0 findings.
- `VEYLO_E2E=1 go test -tags e2e ./e2e`: both window tests pass against the real
  app with 0 `mygo:` runtime warnings.
- `go tool mygo build`: builds `Veylo.exe` and the setup exe on 1.0.0-beta.6.
- `go run ./scripts/archcheck -strict`: green with no baseline file. The claim
  in the previous revision that it was green was wrong: `ui/theme`'s
  `FallbackHits` counter and five dock copy keys used the conversation prefix.
  The counter now carries the UI-thread exemption marker and the dock's own
  chrome copy moved to `wbDock*`; the guard passes for real.
- `-race` for kit/base/agent: runs in CI on Linux; the local Windows toolchain
  cannot link race binaries (mingw lseek failure), so it is not verified here.
- Three-platform `go build`: covered by CI; local builds are Windows-only.
- `go.work` joins the root module and `sdk/` in one workspace (plan layout);
  `go.mod` keeps the `replace`, so a `GOWORK=off` build still resolves the SDK.
- `go tool mygo i18n check`: green (606 messages, en source, zh-Hans), and the
  hard coverage gates (`internal/locales` and `bundled/workbuddy` tests) pass.
- Rust: `cargo build --release --target wasm32-wasip1` builds the PDK and the
  example. On this machine the configured rustup mirror (tuna) has no
  `wasm32-wasip1` component (404), so its std was installed from
  `static.rust-lang.org`; CI installs the target normally.
- `.github/workflows/ci.yml` runs vet, tests, race tests, `archcheck -strict`,
  catalog freshness, `mygo i18n check`, the Go SDK's vet/tests/wasip1 build,
  the wasm32-wasip1 Rust target and `scripts/buildplugins` (which builds the
  Rust example with cargo). The earlier revision said 40
  messages; the catalogs had already grown past that.
- `GOOS=wasip1 GOARCH=wasm go build ./...` in `sdk/`: green; the wasm and host
  tests build a real plugin at test time and skip only when no toolchain can
  target wasip1.
- `go run ./scripts/buildplugins`: builds all four examples.

## What to do next

The review pass below tracked the work that remained when it started. Its
"Gaps after this pass" list is the current one; this section no longer
duplicates it.

## Review pass 2026-12-08 — wiring the mechanisms that existed as packages

A full audit of the plan against the tree found that several planned mechanisms
existed as tested packages but were not connected to the running app, and that
some claimed-complete items were only partial. This pass fixed the wiring and
the gaps below.

Done in this pass:

- **Permission rules are real.** `features/conversation/migrations/0004`
  creates `permission_rules`; `conversation.RuleStore` persists session rules,
  copies them to forks, deletes them with the thread, and lists user rules. The
  app composes it with the user's and workspace's `agent.rules` setting
  (`features/preferences/security.go`, restricted and tighten-only), so
  "Always allow" now survives the turn and the approval card offers it, plus
  "Deny and stop". A remembered shell rule keeps the command's dialect, so
  POSIX argv text cannot authorize a PowerShell command (plan 7.1).
- **Command hooks and hook events.** `agent/hook/command.go` implements
  executable hooks (JSON on stdin/stdout, per-hook timeout capped at 60s) over an
  injected runner; the app supplies a `base/proc` runner and loads user and
  workspace hooks from the restricted `agent.hooks` setting (workspace hooks
  only when trusted, and they can never block). `SessionStart`,
  `UserPromptSubmit`, `PreCompact` and `Stop` are now invoked (loop and runtime),
  and repeated failures notify the user before the hook is disabled.
- **Change tracking and rewind.** `change.Tracker` is constructed per session,
  wired to the executor and `base/blob` (now opened with its migrations), and
  emits `change.recorded`. `session.Actor.PlanRestore/Rewind` restore exact
  pre-images or the shadow snapshot and emit `change.restored`; the read-state
  table (SHA-256) makes the pre-write TOCTOU check effective.
- **Workspace scope.** A session now uses its thread's bound workspace, not the
  current default, and resolves user→workspace settings with the workspace's
  real trust state. `.veylo/mcp.json` contributes servers only in a trusted
  workspace.
- **Turn semantics.** Retry-After is parsed by both adapters and honoured; the
  retry budget is three retries; context-overflow detection forces one summary
  compaction and retries the step; a partial answer is persisted when a turn is
  cancelled or its stream breaks; three identical tool calls inject a reminder.
  A model-profile switch in the composer is applied at the turn boundary: an
  idle thread is reopened from its snapshot with the new provider, base URL,
  credential and context window, and a running turn defers the switch until it
  ends (`SetModel` remains the actor-level primitive). A failed
  turn records a stable `turn.ended.code` (auth, invalid_request, rate_limited,
  server_error, network, api_error, error), derived from the provider's HTTP
  status; the banner shows a localized explanation for the code with the
  provider's detail after it, and the step limit defaults to the plan's 100.
- **Compaction thresholds** are settings (`agent.compact_micro`, default 0.70,
  and `agent.compact_summary`, default 0.85). The engine passes them through
  `prompt.DecideAt`; a value outside (0,1] is ignored, and the summary
  threshold is kept above the micro one so the cheaper step is never skipped.
  `compact.micro` and `compact.boundary` are the events, as before.
- **Persistence.** `EventLog.Append` group-commits overlapping appends in one
  transaction (≤ 20ms window, caller still waits for durability); snapshots are
  written when an append crosses every 500-event boundary and when an actor
  closes; unknown event types and payload versions are skipped with a log line
  instead of being interpreted (`core/upcast.go`). Blob refs are recorded for
  tool artifacts (owner = session), change pre-images and plugin artifacts;
  deleting a thread unrefs its owner, and the app sweeps unreferenced blobs
  older than a day hourly. Event payload versions are handled by `core.Upcast`:
  a v0 payload is read as v1, a newer-than-this-build payload is skipped with a
  warning instead of guessed at, and the switch is where a future v1→v2
  migration goes. This greenfield build ships no historical version because
  there are no old logs to migrate; `core/upcast_test.go` covers the mechanism.
- **Idle sessions** close after ten minutes without an external subscriber or a
  running turn; the usage/recovery watchers are marked internal so they do not
  keep a session resident. The conversation module treats a closed cached actor
  as a cache miss and reopens from the snapshot.
- **Shell execution** goes through a host runner backed by `base/proc` (process
  tree, closed stdin, credential stripping, Windows decoding), prefers pwsh 7,
  falls back to Windows PowerShell, and uses bash for a POSIX dialect when
  available. Command argv is normalised on Windows (case, `.exe/.cmd/.bat`,
  separators) and workspace boundaries resolve symlinks and compare
  case-insensitively. The read-only whitelist also covers `true`, `test`,
  `uname`, `id`, `command -v/-V` and `git shortlog`; the generated V8 matrix
  (ADR 0019) classifies 99.5% of read-only cases without an approval and never
  calls a write read-only. PowerShell plans go through a resident pwsh AST
  helper (started on the first PowerShell plan, reused after; ≈6ms per parse
  locally, ≈2s including its first start) and fall back to the conservative
  tokenizer when pwsh is missing or the script does not parse; cmd remains
  tokenized.
- **Protected paths** now include `.git`, `.veylo/settings.json`, `~/.ssh` and
  shell start-up files, and are passed to the policy.
- **Tool system.** Builtin tool search loads deferred tools; large tool sets are
  deferred automatically; plugin tools derive Access/Tracking from the manifest;
  MCP tools are serial per server and local servers get snapshot tracking;
  plugin `Display` is persisted in `tool.finished` and rendered through the
  `conv.tool.renderer` slot; the reserved plugin slug rule is enforced. Plan
  mode hides tools whose static ceiling is write-only (edit/write/memory)
  instead of offering them and denying every call; shell stays because a
  read-only command is allowed there.
- **Slots.** All 13 slots from plan 4.8 are declared. The composer toolbar,
  header actions, message actions and tool renderers are consumed; the composer
  has slash commands (`/`), mentions (`@`) and an attachment picker fed by data
  slots, with slash results from builtins, plugin commands, MCP prompts and
  skills. The static slot registry freezes after assembly. The shell publishes
  every `When` context key its owners know: thread (active/running/empty),
  workspace (open/git/trust), composer (focused/empty), dock open and the dev
  build flag; the composer's focus state comes from the editor, not a guess.
  In a dev build a render contribution that spends over 2ms on the UI thread is
  reported once, since a render must be a pure view (plan 4.8 rule 5).
  Exclusive slots honor a user preference: the `advanced.slot_preferences`
  setting maps a slot (or `slot/key`) to a contribution ID, and `Pick`/
  `PickKeyed` put that contribution first while a stale ID falls back to the
  deterministic group/rank/source/ID order (plan 4.8 rule 3).
- **Plugin host.** Contribution permissions (`agent:tools`, `agent:hooks`,
  `ui:panel`, `ui:commands`) are enforced at manifest validation and at
  registration; public agent events are forwarded to every active plugin with a
  drop-oldest bounded queue and a `lagged` count; three failures notify; uninstall
  removes plugin data; reload replaces stale tool adapters; panel renders have a
  5s deadline, a coalesced trailing invalidation, a 300ms progress threshold and
  a retry after the first error, and validation notices are no longer erased.
  Panel `onChange` is debounced (150ms, one request in flight, one latest
  pending); typing without a declaring control stays local to the host.
- **MCP.** Servers may be remote URLs; trust is a per-server flag; annotations
  map exactly (read-only → Read, destructive → Destructive); crashed connections
  are dropped and restarted with backoff. Tool-list changes reach the next turn
  because the runtime re-resolves the tool set per turn. Connections are lazy
  (plan 6.7): nothing starts at launch; the first chat turn or the MCP page
  wakes the enabled servers, so their tools join the following turn's frozen
  set.
- **MCP remote OAuth.** A remote server may declare `oauth` (token URL, client
  id, scopes, optional secret); `plugin/mcp` fetches a bearer token with
  `client_credentials` or `refresh_token`, caches it until shortly before
  expiry, sends it on every request and retries once with a fresh token when the
  server answers 401 (`http_oauth_test.go` covers the refresh). The client
  secret is stored through the secret store (`integrations.Deps.Secrets`), never
  in the row; migration `0004_mcp_oauth` adds the token URL, client id and
  scopes, and the MCP form exposes all three plus the secret.
- **Recovery UI.** A resumed thread with `turn.status=interrupted` shows a banner
  with Continue; interrupted tool calls read "interrupted"; expired question and
  plan cards stay answerable and their answers start a new turn.
- **Timeline.** Text is split into paragraph groups and fenced code blocks;
  streaming uses `markdown.Stream` only for the trailing block; code over 40
  lines folds; tool output shows the last 20 lines with a full-output action.
- **Design system.** User interface zoom is a setting applied with
  `c.SetZoom`; text scale stays a separate token transform. The accent is
  repaired after following the system accent;
  contrast repair can move a foreground toward either end of the lightness axis
  (the success role was previously unrepaired); PageTitle follows text scale; a
  built-in-theme contrast test enforces plan 4.3 across appearance and
  high-contrast; the gallery has its high-contrast pass and now covers every
  pattern plus the inline basics. An icon-only control
  without an `A11yName` logs one warning per element (the glyph name is still
  used as a fallback label), as plan 4.7 requires.
- **UI-thread IO.** The per-frame inputs are cached: appearance mode/contrast,
  the selected light/dark theme IDs and the default workspace live in
  `preferences.State` and are refreshed by the settings listener, so
  `slotContext` and `chatThemeInputs` do not query SQLite in a frame. Remaining
  preference reads happen at start-up or on a user action.
- **i18n.** Relative time and dates go through mygo's CLDR formatters; the native
  menu and window title rebuild on `OnLocaleChanged`; JSON settings values are
  shown instead of an empty editor.
- **Settings.** Light and dark theme IDs are settings, plugin themes load into
  the registry, and a shortcuts page reads/writes per-command bindings with
  duplicate detection; the global key handler and menu use those bindings.
- **Model layer.** The OpenAI Responses API has its own adapter (SSE text,
  function calls, reasoning items replayed as `Opaque`, usage and failures);
  profiles can select `openai-responses`. Provider construction moved to a
  family registry (`models.RegisterProvider`) with built-in chat, Responses and
  Anthropic factories, so a bundled extension registers its own family instead
  of the factory hardcoding it.
- **Module contract and lifecycle.** `workbench.Module` is declared and every
  feature implements it (including an empty `Contribute` for automation). The
  app keeps one ordered module list: `Contribute` runs before the registry
  freezes, `Start` runs after the first frame with a 2s per-module budget, and
  `Close` stops modules in reverse under 5s after cancelling open turns.
  `wire.go` states the construction order and `lifecycle.go` owns start/stop and
  the blob sweep; `App` no longer starts modules in its constructor.
- **Feature state.** Every feature now declares its page state in a `state.go`
  (plan 3.6): the view model plus its page-local fields (drafts, errors,
  loading flags, list projections). `App` keeps one `State` per feature and
  mutates it only on the UI thread; the session, subscription and provider
  handles stay in `App` as wiring. Shell chrome moved into `shell.State`
  (`SidebarOpen`, `ExpandedGroups`, `DockOpen`, `DockWanted`).
- **Commands and shortcuts.** The rebindable shortcut rows name
  `workbench/command` entries; the global key handler invokes the registry, and
  the settings page pushes a rebind through `Registry.SetKeys`, which recomputes
  the accelerator and conflict tables after the contribution freeze. The
  palette hint and the native menu accelerator therefore show the user's
  binding, not the default. Missing actions (`app.sidebar`, `app.chat`) were
  registered so every shortcut has a command.
- **Bundled extensions.** WorkBuddy's proxy page is a `settings.page`
  contribution with `Source: Bundled`; the app no longer has a proxy page case
  or a bundled-specific page switch for it.
- **End-to-end.** `e2e/automation_test.go` drives a real window through the
  MyGo automation plugin: it builds the app with `-tags e2e`, sets
  `MYGO_AUTOMATION`, fills the composer with `act setValue` and opens settings,
  asserting the accessibility tree. Release builds do not import the plugin.
- **Observability.** The `/settings/audit` page lists tool decisions,
  interactions and change records from the open session and filters them by
  category (decisions, interactions, changes); the dev-only dock
  "Session events" panel shows a provider-call trace (a `tracedProvider` wraps
  every Stream call with model, counts, duration, usage and outcome) above the
  raw event ring; "Export diagnostics" (palette) writes a redacted JSON bundle
  of version, resolved settings and recent events.

Gaps after this pass (verified, not claims):

- Chat Completions has no opaque reasoning channel, so it keeps reasoning as
  text; the Responses and Anthropic adapters persist their opaque blocks.
- Hover and pressed states cannot be shown statically in the gallery; they are
  exercised by the component tests and visible when interacting with it.
- V4 (Linux keychain) remains unmeasured; V1, V3, V5, V6, V7 and V8 are
  partially measured (ADR 0019). V8 now has a generated 2,390-case command
  matrix (99.5% read-only recall, no write called read-only); it is not a
  sample of real user commands. V5's AST helper is measured on this Windows
  host (reused parse ≈6ms; first start ≈2s) but not on macOS/Linux, and
  cmd.exe still has only the conservative tokenizer. V3 and V7 have real
  benchmarks; the window's GPU commit and p95 under a compositor are not
  measured.
- End-to-end window automation exists (`e2e/automation_test.go`, build tag
  `e2e`): it launches the real app with MyGo's automation plugin, types into the
  composer and opens settings through the accessibility tree, and passes on
  this machine. CI runs it only on a manual dispatch with `VEYLO_E2E=true`,
  because hosted runners often have no display; it is not part of the blocking
  pipeline.
- The updater (plan 7.6) is not wired: mygo's Updater installs only signed
  builds configured through `mygo.json` updates (public key + feed), and this
  repository has no release feed or signing key. The version is injected with
  `-ldflags`, the single-instance lock forwards a second launch's directory
  argument to the running instance, and the CI matrix exists; signing and the
  update channel remain release-infrastructure work.

## Completion audit (2026-12-08)

Checked against plan v2 section by section, not against earlier claims:

- §3 architecture: layers and `archcheck -strict` are green; `contract`,
  `workbench.Module`, `wire.go`/`lifecycle.go`, the dispatcher, the bus,
  WAL/blob persistence, settings scopes/trust, secrets and i18n are wired;
  `go.work` joins `sdk/`. Feature page state lives in `state.go`.
- §4 design system: three token layers, theme resolution/contrast repair, the
  component and pattern library, all 13 slots (with user preference for
  exclusive ones), plugin UI snapshots, the timeline's block split/folding and
  the gallery are present; the gallery renders both appearances, two text
  scales and high contrast.
- §5 agent: the pure package DAG, Runtime facade, session actor, event model and
  subscriptions, turn loop (retry/overflow/steer/step limit/error code), model
  families and opaque replay, tool contract/naming/freeze, four-phase executor,
  policy (interactive modes, rules per dialect, hard boundaries), the shell
  parser corpus with its resident PowerShell AST helper, hooks, interactions,
  recovery, rollback levels, context assembly and
  configurable compaction, subagents (mode intersection, depth 1), memory and
  skills are implemented and tested.
- §6 plugins/MCP: manifest/grant/wazero/host/ABI, declarative panels, MCP
  stdio+HTTP with OAuth and lazy start, consent, supervision, elicitation, and
  the bundled WorkBuddy extension are wired.
- §7 other: security summary behaviours, one command registry for
  palette/menu/shortcuts/plugins, context keys, structured logs with
  redaction, audit page, diagnostics export, provider-call inspector, the test
  strategy (golden events, crash injection, projection table, shell corpus,
  real wasm, window automation) and single-instance/launch arguments are
  present. V3/V7/V8 now have measurements in ADR 0019.
- §8 validation: V2/V9 pass; V1/V3/V5/V6/V7/V8 partial with evidence; V4 has
  no Linux host here. §10's teardown is complete: the legacy engine, store,
  domain, tools and goja host are deleted, with no migration or dual path.
- §11 non-goals are respected: no DI container, generic repository, second
  plugin runtime, plugin-drawn native UI, or themeable layout tokens.

The items under "Gaps after this pass" are the only ones not evidenced above;
each is bound by an external API, an unavailable OS, release infrastructure, or
a platform not present here. The PowerShell AST helper is implemented and
verified on Windows, with the conservative tokenizer as its documented
fallback.

## MyGo 1.0 migration (2026-12-08)

`github.com/egoist/mygo` and `mygo-cli` are at `1.0.0-beta.6`, and every view
follows the retained, signal-driven model from
<https://mygo.run/zh/docs/ui/migration>. See ADR 0020 for the decisions; the
mechanical evidence is:

- `go tool mygo migrate-ui -write .` rewrote 82 files and left 873
  `// TODO(mygo 1.0)` markers; the count is now 0 — each marker was replaced by
  real 1.0 semantics (signals, `ui.Dynamic`/`Show`/`For`/`DynamicOn`, style
  states, handlers), not deleted.
- No `ui.Context` parameters, `ui.Local`, `ui.Handle`, `ui.ListState`,
  `ui.Modal`, chained style setters or `Clicked()/Hovered()/Pressed()` remain.
- `App.view` writes nothing: `tick` (queued UI work, route preparation, shell
  visibility) runs inside
  `ui.Watch(func() uint64 { return a.uiRev.Get() }, …)`, and every route is
  split into a `prepare*` half that writes signals and a draw-only half. This
  was found by running the real window, not by the compiler: the first version
  put `tick` in the view body and the engine reported
  "writes a signal while a component's body … runs" plus
  "reads a signal outside any binding".
- Verification: `go build ./...`, `go vet ./...`, `go tool mygo vet` (0),
  `staticcheck` (0), `archcheck -strict` (0), `go test ./...`, the two window
  e2e tests (0 runtime warnings), `mygo generate` idempotent, `mygo i18n check`
  (606), SDK vet/test/wasip1 build, `scripts/buildplugins` (4 examples) and
  `mygo build` (Veylo.exe + setup exe). `-race` still cannot link on this
  Windows host and stays a CI gate.
- The UI tests now assert the retained model at run time (`internal/ui/uitest`),
  which is stricter than `mygo vet`: it found two violations the static check
  passed — the workspace tree read `Entries` inside `Show`'s mount body, and the
  model settings page read its banner text at mount. Both are `ui.Dynamic` now.
