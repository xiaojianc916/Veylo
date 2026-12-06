# Architecture (v2)

This directory documents the architecture described in `D:\重构方案\项目重构方案v2.md`
and how the code maps onto it. The ADRs in `docs/adr/` record the decisions;
this page is the map and the honest status.

## Layers

```
L6  cmd/poietica → internal/app        composition root
L5  internal/features, internal/bundled  business features, official extensions
L4  internal/plugin/view               plugin UI adaptation
L3  internal/workbench, internal/plugin  shell + slots, headless plugin host
L2  internal/ui, internal/agent        design system, agent library
L1  internal/contract, internal/locales  cross-feature contracts, catalogs
L0  internal/kit, internal/base        small tools, infrastructure adapters
```

`go run ./scripts/archcheck -strict` enforces the dependency table from plan
§3.3. The baseline file is deleted; a violation now fails the check.

## Package map

| Plan section | Package | State |
| --- | --- | --- |
| 3.2 skeleton, 3.5 lifecycle | `cmd/poietica`, `internal/app` | main delegates to `app.Run`; single-instance lock, layout, logging and the module wiring live here. The composition root constructs only the current modules and the shell. |
| 3.3 dependency rules | `scripts/archcheck` | Enforced with no baseline. The old agent, store, domain, tools and plugin packages are deleted; `bundled/workbuddy` has no package-level mutable state. |
| 3.4 contract layer | `internal/contract` | Thread, workspace, model and usage contracts plus the slot table. |
| 3.6 UI dispatcher | `internal/workbench/dispatch` | Implemented and tested: one main-thread drain per frame. |
| 3.7 bus and backpressure | `internal/base/bus` | Bounded queues, DropOldest with Lagged, Coalesce by key; publishing never blocks. |
| 3.8 persistence | `internal/base/db`, `internal/base/blob` | WAL + `synchronous=FULL`, per-module migrations, backup before migrating, downgrade guard (read-only), CAS with refs and GC. |
| 3.9 settings and trust | `internal/base/setting` | Schema registry, scopes, restricted keys with a tighten callback, workspace file hashing and per-content confirmation. |
| 3.10 secrets | `internal/base/secret` | Keychain, encrypted large values with a keychain-held data key, explicit memory/file fallback, env override, redaction. |
| 3.11 i18n | `internal/locales` | Started: `mygo.json` catalogs (`en` source, `zh-Hans`), generated `catalog_gen.go`, shell and conversation copy migrated. Feature pages, bundled WorkBuddy and `ds` strings are still hardcoded. |
| 4 tokens and themes | `internal/ui/token`, `internal/ui/theme` | Three token layers, JSON themes with whitelist validation, OKLCH seed derivation, explicit overrides, contrast repair, accessibility transforms, immutable `Resolved`, LRU cache, token scope stack. |
| 4 components | `internal/ui/comp`, `internal/ui/pattern`, `internal/ui/gallery` | Core components and patterns with pure style functions and state matrices; gallery renders both appearances at two text scales. The shell resolves the theme once per frame and draws with `theme.T`; `design.go` and its `p*` palette helpers are gone. The gallery is not yet a dev route. |
| 4 icons | `internal/ui/icon` | Typed names generated from the existing Lucide-style paths. |
| 4.8 slots | `internal/workbench/slot` | Declarations, deterministic ordering, cardinalities, compiled `When`, plugin-safe add/remove, diagnostics. |
| 4.9 plugin panels | — | **Not implemented** (P5). |
| 4.10 timeline | — | **Not implemented** as a feature; the agent history/transcript projections it needs exist. |
| 5.1 agent DAG | `internal/agent/{core,llm,tool,policy,hook,store,prompt,change,exec,loop,session,tools}` | Implemented as a pure library and the only agent; the legacy engine was deleted in P4. |
| 5.2 facade | `internal/agent.NewRuntime` | The only facade; the app opens sessions through it. |
| 5.3 actor | `internal/agent/session` | Single writer, command serialization, idle state, ring buffer, merged live state, cursor subscriptions, forks. |
| 5.4 events | `internal/agent/core` | v2 dotted wire vocabulary (`Type*` constants); payload versions field present. |
| 5.5 backpressure | `internal/agent/session`, `internal/agent/store` | Cursor reads plus `LiveState`; `Lag` and drop semantics on the app bus. |
| 5.6 turn loop | `internal/agent/loop` | Prepare/request/stream/tools/finish with steer, step limit, stream-interruption policy, opaque persistence. |
| 5.7 models | `internal/agent/llm` (+ `openai`, `anthropic`), `features/models` | Normalized stream, retry classification, opaque blocks replayed only to the same family/model, deterministic provider call IDs, a per-profile `llm.Limiter` (token bucket, concurrent stream cap, 429 cooldown), and `llm.ConvertSchema` for `Caps.SchemaDialect` (default/openai/anthropic pass through; conservative validates, drops annotations and rejects unsupported tools). |
| 5.8 tools | `internal/agent/tool`, `internal/agent/tools` | Plan/Run contract, naming and conflict rules, frozen tool sets, JSON Schema validation; read/write/edit/shell/glob/grep/fetch/skill/memory/task/ask_user/submit_plan/todo builtins. |
| 5.9 pipeline | `internal/agent/exec` | Four phases; batched approval with remember-as-rule re-judging; conflict-free parallel waves; `tool.started` before the side effect; output budgets; PostToolUse notes. |
| 5.10 policy | `internal/agent/policy` | Structured targets, deny>ask>allow per target, mode defaults, hard boundaries, dynamic targets, hook tightening. |
| 5.11 shell | `internal/agent/policy/shellparse` | POSIX parsed with mvdan.cc/sh (pipes, lists, substitutions, compound commands, wrappers, `-c` literals), dangerous-argument and read-only classification; conservative PowerShell/cmd fallbacks. The PowerShell AST helper process is not built yet. |
| 5.12 hooks | `internal/agent/hook` | Ordered sources, failure semantics per event, user-only allow, `failure:block`, auto-disable, context cap, Stop continuation limit. |
| 5.13 interactions | `internal/agent/core` | Interaction/Interactor types and headless strategy; the actor brokers answers. |
| 5.14 recovery | `internal/agent/session` | Draft retention, started/not-started settlement, interaction expiry, interrupted turn, `recovery.applied`, idempotent. |
| 5.15 rollback | `internal/agent/change` | L1 exact pre-images, L2 shadow Git snapshot, L3 irreversibility report, conflict detection, TOCTOU verify. |
| 5.16 context | `internal/agent/prompt` | Cache-friendly order, deferred tool index, repair pairing, microcompaction, summary compaction. The skill catalog, project instructions, memory indexes and subagent catalog are wired from `features/integrations`; summary compaction uses the `compact` role model through the app. |
| 5.17/5.18 subagents, memory, skills | `features/integrations`, `internal/agent/tools`, `internal/app` | Skill discovery/listing/body loading, subagent definition management, and the `task` tool spawning foreground or background child sessions with the definition's prompt, model role, mode and tool filter. Background reports arrive as reminders; spawned/finished events let startup recovery reopen interrupted children, and parent recovery attaches the child's partial report. Memory notes and indexes are read/written by the `memory` tool. |
| 3.2 features (slices so far) | `internal/features/conversation` (+ `view`), `internal/features/models` (+ `view`), `internal/features/usage` (+ `view`), `internal/features/preferences`, `internal/features/workspace` (+ `view`), `internal/features/automation` (+ `view`), `internal/features/integrations` (+ `view`) | Conversation: module contract, thread table, SQLite event log/snapshots/drafts, service, interactor, timeline, composer, approval cards, new-chat home. Models: profiles, roles, capabilities, pricing, secret refs, a seeded default profile, provider factory, composer picker and settings page. Usage: per-turn usage rows, event backfill, usage page and today badge/statusbar contribution. Preferences: settings declarations, generated pages, appearance preview, about, agent/memory/persona/capabilities/storage pages, and appearance/workspace/notification settings wired to consumers. Workspace: trust state, symlink-safe tree/preview, Git status/diff, trusted command runner, and the file/review/terminal panes. Automation: interval/daily jobs, headless thread starts through the contract, scheduler and editor. Integrations: plugin management through a headless port (empty until P5), MCP server CRUD, skill discovery with per-path enable state and prompt listing, subagent discovery, and the migrated plugins/skills/MCP/subagents settings pages. The old transcript, dock, plugin panels, legacy engine and legacy packages are gone; `/threads/{id}` renders the conversation module. There is no compatibility path or data migration; the app writes only the canonical new tables. App is composition root + shell. WorkBuddy is `internal/bundled/workbuddy` and the app only wires it through `internal/app/bundled.go`. |
| 6 plugins | — | **Not implemented.** The goja host was removed with the P4 teardown; WASM/MCP host, sdk and examples land in P5. |
| 7 other | partially | proc (process tree, env sanitization, Windows decoding), logx (rotation, redaction), command registry, routes, schema settings pages. |

## Deviations from the plan, and why

- The rewrite was staged, not a single cut-over: the new runtime and modules
  were built and tested first, then the legacy engine and packages were
  deleted. There is no coexistence layer left. `archcheck` enforces the
  boundaries; the baseline file is deleted and `-strict` is green.
- The event constants use `Type*` identifiers (`TypeToolFinished`) rather than
  `Event*`; the wire values are exactly the plan's dotted names.
- `agent.NewRuntime` is the only facade; `agent.New` no longer exists.
- Tables use the plan's canonical names (`threads`, `session_events`,
  `session_snapshots`, `session_drafts`, `settings`); the earlier prefixes
  were removed together with the legacy engine, and no migration from old
  tables is kept because the app has no existing users.
- WorkBuddy lives in `internal/bundled/workbuddy` with its page, dialogs and
  model registration; the app names it only in `internal/app/bundled.go`.
- The generated locale catalog imports MyGo's own `locales/zh-Hans` package so
  built-in controls are translated; `archcheck` allows that one import beyond
  `mygo/i18n`.
- Until the app adopts `workbench/shell` and its slot regions, bundled pages are
  delegated through a small app-owned page/dialog interface rather than the
  `settings.page` slot. The extension itself already has the module contract and
  contributes no app-private state.

## Status

See `docs/architecture/STATUS.md` for the phase checklist and what remains.
