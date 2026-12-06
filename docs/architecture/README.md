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

`go run ./scripts/archcheck` enforces the dependency table from plan §3.3. Its
baseline lists violations inherited from the pre-refactor code; entries are
removed as phases complete. The final phase deletes the baseline and runs
`-strict`.

## Package map

| Plan section | Package | State |
| --- | --- | --- |
| 3.2 skeleton, 3.5 lifecycle | `cmd/poietica`, `internal/app` | main delegates to `app.Run`; single-instance lock, layout, logging are wired. The composition root still constructs the legacy app objects during the migration. |
| 3.3 dependency rules | `scripts/archcheck` | Enforced. 53 legacy violations are baselined (old `internal/agent/*`, old app globals). New code introduces none. |
| 3.4 contract layer | `internal/contract` | Thread, workspace, model and usage contracts plus the slot table. |
| 3.6 UI dispatcher | `internal/workbench/dispatch` | Implemented and tested: one main-thread drain per frame. |
| 3.7 bus and backpressure | `internal/base/bus` | Bounded queues, DropOldest with Lagged, Coalesce by key; publishing never blocks. |
| 3.8 persistence | `internal/base/db`, `internal/base/blob` | WAL + `synchronous=FULL`, per-module migrations, backup before migrating, downgrade guard (read-only), CAS with refs and GC. |
| 3.9 settings and trust | `internal/base/setting` | Schema registry, scopes, restricted keys with a tighten callback, workspace file hashing and per-content confirmation. |
| 3.10 secrets | `internal/base/secret` | Keychain, encrypted large values with a keychain-held data key, explicit memory/file fallback, env override, redaction. |
| 3.11 i18n | — | **Not implemented.** The app still ships hardcoded Chinese copy; `internal/locales` does not exist yet. |
| 4 tokens and themes | `internal/ui/token`, `internal/ui/theme` | Three token layers, JSON themes with whitelist validation, OKLCH seed derivation, explicit overrides, contrast repair, accessibility transforms, immutable `Resolved`, LRU cache, token scope stack. |
| 4 components | `internal/ui/comp`, `internal/ui/pattern`, `internal/ui/gallery` | Core components and patterns with pure style functions and state matrices; gallery renders both appearances at two text scales. The legacy shell still uses its own `p*` helpers until P4. |
| 4 icons | `internal/ui/icon` | Typed names generated from the existing Lucide-style paths. |
| 4.8 slots | `internal/workbench/slot` | Declarations, deterministic ordering, cardinalities, compiled `When`, plugin-safe add/remove, diagnostics. |
| 4.9 plugin panels | — | **Not implemented** (P5). |
| 4.10 timeline | — | **Not implemented** as a feature; the agent history/transcript projections it needs exist. |
| 5.1 agent DAG | `internal/agent/{core,llm,tool,policy,hook,store,prompt,change,exec,loop,session,tools}` | Implemented as a pure library. The legacy ZCode-shaped agent still powers the running app until P4. |
| 5.2 facade | `internal/agent.NewRuntime` | New `Runtime` facade; the legacy `agent.New` remains for the app. |
| 5.3 actor | `internal/agent/session` | Single writer, command serialization, idle state, ring buffer, merged live state, cursor subscriptions, forks. |
| 5.4 events | `internal/agent/core` | v2 dotted vocabulary (`Type*` constants) alongside the legacy event types; payload versions field present. |
| 5.5 backpressure | `internal/agent/session`, `internal/agent/store` | Cursor reads plus `LiveState`; `Lag` and drop semantics on the app bus. |
| 5.6 turn loop | `internal/agent/loop` | Prepare/request/stream/tools/finish with steer, step limit, stream-interruption policy, opaque persistence. |
| 5.7 models | `internal/agent/llm` (+ `openai`, `anthropic`) | Normalized stream, retry classification, opaque blocks replayed only to the same family/model, deterministic provider call IDs. Per-provider rate limiting and schema dialect conversion are not yet implemented. |
| 5.8 tools | `internal/agent/tool`, `internal/agent/tools` | Plan/Run contract, naming and conflict rules, frozen tool sets, JSON Schema validation; read/write/edit/shell/glob/grep builtins. ask/plan/task/todo/skill/memory/web are not yet built. |
| 5.9 pipeline | `internal/agent/exec` | Four phases; batched approval with remember-as-rule re-judging; conflict-free parallel waves; `tool.started` before the side effect; output budgets; PostToolUse notes. |
| 5.10 policy | `internal/agent/policy` | Structured targets, deny>ask>allow per target, mode defaults, hard boundaries, dynamic targets, hook tightening. |
| 5.11 shell | `internal/agent/policy/shellparse` | POSIX parsed with mvdan.cc/sh (pipes, lists, substitutions, compound commands, wrappers, `-c` literals), dangerous-argument and read-only classification; conservative PowerShell/cmd fallbacks. The PowerShell AST helper process is not built yet. |
| 5.12 hooks | `internal/agent/hook` | Ordered sources, failure semantics per event, user-only allow, `failure:block`, auto-disable, context cap, Stop continuation limit. |
| 5.13 interactions | `internal/agent/core` | Interaction/Interactor types and headless strategy; the actor brokers answers. |
| 5.14 recovery | `internal/agent/session` | Draft retention, started/not-started settlement, interaction expiry, interrupted turn, `recovery.applied`, idempotent. |
| 5.15 rollback | `internal/agent/change` | L1 exact pre-images, L2 shadow Git snapshot, L3 irreversibility report, conflict detection, TOCTOU verify. |
| 5.16 context | `internal/agent/prompt` | Cache-friendly order, deferred tool index, repair pairing, microcompaction, summary compaction. The skill catalog is wired from `features/integrations` through `prompt.SkillSource`; instruction and memory sources are still open. |
| 5.17/5.18 subagents, memory, skills | `features/integrations` | Skill discovery/listing and subagent definition management are implemented; child sessions on the new runtime and memory tools are not. |
| 3.2 features (slices so far) | `internal/features/conversation` (+ `view`), `internal/features/models` (+ `view`), `internal/features/usage` (+ `view`), `internal/features/preferences`, `internal/features/workspace` (+ `view`), `internal/features/automation` (+ `view`), `internal/features/integrations` (+ `view`) | Conversation: module contract, thread table, SQLite event log/snapshots/drafts, service, interactor, timeline, composer, approval cards, new-chat home. Models: profiles, roles, capabilities, pricing, secret refs, legacy import, provider factory, composer picker. Usage: per-turn usage rows, event backfill and legacy import, usage page and today badge/statusbar contribution. Preferences: settings declarations, generated pages, appearance preview, about, legacy import, and appearance/workspace/notification settings wired to consumers. Workspace: trust state, symlink-safe tree/preview, Git status/diff, trusted command runner, and the file/review/terminal panes. Automation: interval/daily jobs, headless thread starts through the contract, scheduler and editor. Integrations: plugin management through a headless port (empty until P5), MCP server CRUD, skill discovery with per-path enable state and prompt listing, subagent discovery, and the migrated plugins/skills/MCP/subagents settings pages. The old transcript, dock, plugin panels, legacy engine and legacy packages are gone; `/threads/{id}` renders the conversation module and old threads are imported from the legacy tables once. App is now composition root + shell. WorkBuddy remains an app page until P5. |
| 6 plugins | — | **Not implemented.** The goja host was removed with the P4 teardown; WASM/MCP host, sdk and examples land in P5. |
| 7 other | partially | proc (process tree, env sanitization, Windows decoding), logx (rotation, redaction), command registry, routes, schema settings pages. |

## Deviations from the plan, and why

- The legacy agent and the new agent coexist. The plan's phases replace code in
  place; doing that in one step would leave the app broken for a long time, so
  the new mechanisms were built and tested first, with the app still on the old
  engine. `archcheck` keeps the boundary honest: nothing new imports the legacy
  packages, and the legacy violations are explicitly baselined.
- The new event vocabulary uses `Type*` identifiers (`TypeToolFinished`) instead
  of `Event*` because the legacy core already owns those names. The wire values
  are exactly the plan's dotted names.
- `agent.NewRuntime` is the v2 facade; `agent.New` is the legacy constructor.
  The app opens `NewRuntime` for `/chat`; the legacy engine still serves the
  old thread pages until the rest of P4 lands.
- The new tables are prefixed because the legacy engine owns the unprefixed
  ones in the same database: `conv_threads`, `agent_session_events`,
  `agent_session_snapshots`, `agent_session_drafts`, `app_settings` and
  `app_setting_workspace_confirm`. The prefixes disappear when the legacy
  packages are deleted.

## Status

See `docs/architecture/STATUS.md` for the phase checklist and what remains.
