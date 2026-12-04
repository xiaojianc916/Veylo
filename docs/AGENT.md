# Agent runtime (ZCode-shaped, Go implementation)

Poietica does not embed a JavaScript agent. The runtime is a Go package
(`internal/agent`) that reproduces the shape of
[ZCode](https://github.com/zai-org/ZCode)'s query loop: one provider-neutral
turn loop, a declared tool contract, a permission service, bounded context,
steer/follow-up input, hooks, and read-only subagents. It is deliberately not a
CLI and has no terminal UI; the only caller is the desktop application.

```
user message
     │
     ▼
 Send / SendWithIntent ──► store.AppendMessage
     │                         │
     │                         ├─ idle: start(thread) ──► runLoop (goroutine)
     │                         └─ busy: queue or steer flag
     ▼
 runLoop
   ├─ buildSystemPrompt(thread)
   ├─ compactForRequest(store.ListMessages)
   ├─ providers.StreamWithRetry ──► typed events (text/reasoning/tool deltas)
   ├─ consume ──► live snapshot + persisted assistant message
   ├─ no tool calls? ──► finish(completed) or one more round for steer
   └─ tool calls ──► runTool
                       ├─ PreToolUse hooks (plugins)
                       ├─ permission.Decide(posture, tool contract, args)
                       ├─ ask ──► approval row + approveCh wait
                       ├─ execute with timeout, output bound, artifact spill
                       ├─ PostToolUse hooks (plugins)
                       └─ append tool result message, next round
```

---

## 1. Package map

| File | Responsibility |
| --- | --- |
| `internal/agent/engine.go` | `Engine`, live runs, queue, send/stop/retry, approvals, snapshots, listeners, completion |
| `internal/agent/run.go` | the turn loop, stream consumption, tool dispatch, approval wait, output spill |
| `internal/agent/prompt.go` | system prompt layers, provider message conversion, context estimate and compaction |
| `internal/agent/permission.go` | the five postures and the allow / ask / deny matrix |
| `internal/agent/subagent.go` | read-only `agent_task` nested loop |
| `internal/agent/providers/` | provider-neutral `Client`, OpenAI-compatible, Anthropic, offline demo, retry |
| `internal/tools/` | tool registry and built-in workspace tools |
| `internal/domain/` | `Thread`, `Message`, `Part`, `ToolCall`, `Run`, `Approval`, postures |
| `internal/app/` | subscribes to engine events, renders live snapshots, persists nothing itself |

The dependency direction is one-way: `app → agent → tools/providers → domain`,
and `agent → store → domain`. Tools never import the engine.

---

## 2. Turn lifecycle

### Send while idle

1. `SendWithIntent` appends the user message and optionally derives a title.
2. `start` creates a `liveRun` (run row, cancel function, approval channel) and
   publishes it under `runs[threadID]`.
3. A goroutine calls `runLoop`; the UI is notified immediately and paints the
   pending state from `Snapshot`.

### Send while a run is live

- `IntentFollowUp` appends the message to `queue[threadID]`. `finish` starts the
  next queued message as a new run.
- `IntentSteer` only sets `lr.steer`. The flag is read and cleared under the
  same lock as the message list, so a steer message is either seen by the
  current request or by the next round — never lost.
- The composer exposes this as the 插话 toggle; the queue depth is shown above
  the input.

### Finish

`finish` writes the run row, clears `pending`, closes the live snapshot, calls
listeners, and drains the queue. Cancellation is a context cancel from `Stop`;
the loop records `cancelled` and keeps the partial assistant message.

---

## 3. Provider-neutral streaming

`providers.Client` is the only boundary that knows an API shape:

```go
type Request struct {
    Model, System string
    Messages      []Message
    Tools         []ToolSpec
    MaxTokens     int
    Temperature   float64
}
type Client interface {
    Stream(ctx context.Context, req Request) (<-chan Event, error)
}
```

Adapters:

- **OpenAI-compatible** — `/chat/completions` with SSE: `data:` deltas,
  tool-call fragments assembled by index.
- **Anthropic** — Messages API with SSE content blocks: text, thinking, and
  `tool_use`/`tool_result` conversion.
- **Demo** — deterministic offline provider so a fresh install can run a
  message and a tool without credentials.
- `StreamWithRetry` retries transient 429/5xx/network failures with backoff
  before any content arrives; once content starts, errors surface to the run.

Typed events keep the loop provider-independent: text delta, reasoning delta,
tool-call start/delta/end, usage, done, error. The UI renders from the same
snapshot regardless of provider.

---

## 4. Tool contract

A tool declares what it may do; the permission service never switches on tool
names.

```go
type Tool struct {
    Name, Description string
    Parameters        json.RawMessage // JSON Schema
    ReadOnly          bool
    Destructive       bool
    DestructiveFunc   func(args json.RawMessage) bool
    SideEffect        string // none | session | workspace | system | network
    Permission        string // read | edit | shell | network | plugin | interaction
    Risk              string // low | medium | high | critical
    AlwaysAsk         bool
    MaxOutput         int
    Timeout           time.Duration
    Source            string // builtin or plugin id
    Run               func(ctx, args, Env) (string, error)
}
```

Built-ins: `read_file`, `write_file`, `edit_file`, `list_directory`,
`search_files`, `run_command`, `git_status`, `git_diff`, `agent_task`,
`submit_plan`, `ask_user`. Paths are resolved and clamped to
the thread's workspace; symlink and `..` escapes are rejected. `run_command` is
non-interactive, has a timeout, and marks destructive command lines through
`DestructiveFunc`.

Plugin tools enter the same registry with `Source = plugin id`, so approval,
hooks, timeout, output bounds and plan-mode denial apply identically.

---

## 5. Permissions and postures

`Decide(mode, tool, args)` returns `allow`, `ask`, or `deny`.

| Posture | Read-only | Workspace edit | Shell / side effect | Destructive | AlwaysAsk |
| --- | --- | --- | --- | --- | --- |
| `plan` | allow | deny | deny | deny | ask |
| `build` | allow | ask | ask | ask | ask |
| `edit` | allow | allow | ask | ask | ask |
| `yolo` | allow | allow | allow | allow | ask |
| `guarded` | allow | allow | allow | ask | ask |

`AlwaysAsk` wins everywhere. A denial is written as a tool error the model can
read; the loop continues, and the UI shows the denial inline. An approval is a
row in SQLite plus a live `approval` in the snapshot; `ResolveApproval` writes
the decision and wakes the waiting tool.

---

## 6. Context management

`EstimateTokens` is conservative (content + JSON structure per message) because
providers do not expose their tokenizer. `compactForRequest` uses
`agent.context_budget` from settings:

1. If the estimate fits, send everything.
2. **Microcompact**: old tool results are replaced with short placeholders,
   oldest first, keeping the latest results and every call/result pairing.
3. **Drop turns**: drop the oldest complete turns, never splitting an
   assistant tool-call message from its tool results.
4. If still over budget, insert a single compaction marker and keep the most
   recent messages.

Tool output beyond `MaxOutput` (or the executor default) is written to
`<data>/artifacts/<call>.txt`; the model and timeline see a bounded preview
plus the artifact path. The composer can show an `EstimateTokens` gauge.

The system prompt is layered, like ZCode:

1. identity and operating rules;
2. OS, architecture, workspace, shell flavor;
3. collaboration posture (plan / goal);
4. workspace `AGENTS.md` (bounded);
5. user's extra system instructions from settings.

---

## 7. Interactive tools: plan and questions

Two read-only tools suspend the turn and hand the decision to the composer,
mirroring ZCode's plan exit and question interactions:

- **`submit_plan`** publishes `PlanRequest{ID, Title, Markdown, Path}` on the
  live snapshot and waits. The composer renders the plan dock; `approve`
  switches the thread from plan to build and resolves the tool with
  `{"decision":"approve"}`, while `revise`/`reject` keep plan mode and return
  the feedback to the model.
- **`ask_user`** publishes a `QuestionRequest` group. The composer replaces its
  input with the question panel; `ResolveQuestion` returns each question's
  picked option ids, written answer and skipped flag as JSON, and a dismissal
  returns every question skipped.

Both wait on a buffered channel and are cancelled by the run context. They are
excluded from subagents, so a delegated investigation cannot block on a person.

## 8. Hooks and subagents

- **PreToolUse** runs runtime-plugin hooks before permission checks. A hook may
  deny with a reason or rewrite the arguments.
- **PostToolUse** observes the result or error; it cannot change the result.
- **`agent_task`** starts a nested, read-only loop, recorded as a
  `SubagentSession` (id = the tool call id) with a transcript, status and a
  cancel function; the right dock's 子代理 group renders those sessions:
  - only read-only, non-destructive tools;
  - depth-limited (no recursion);
  - own run row and token usage;
  - returns a concise report to the parent as a tool result.

The subagent is why the read-only tool set must stay genuinely read-only: the
permission service enforces that at the registry boundary, not by prompt alone.

---

## 9. Live state and persistence

`Snapshot(threadID)` returns an immutable copy of:

```go
RunID, Status, Error, Assistant *Message, Pending *Approval,
Plan *PlanRequest, Question *QuestionRequest, Usage, StartedAt
```

The UI reads it while a run is active and falls back to SQLite after
completion. Persistence is deliberately separate from live state:

- **SQLite** owns durable facts: threads, messages, runs, approvals, usage.
- **Engine memory** owns only the in-flight run: partial text, pending tool
  calls, approval wait, queue, steer flag, cancel function.
- **Plugin VMs** own only plugin-local globals; durable plugin data goes through
  `host.storage`.

This split is why a crash loses at most the in-flight turn, and why the UI can
stream without a serialization boundary.

---

## 10. ZCode mapping

| ZCode concept | Poietica implementation |
| --- | --- |
| query loop | `runLoop` until no tool calls and no steer |
| collaboration modes | five postures in `permission.Decide` |
| tool contract | `tools.Tool` metadata; no name checks |
| permission service | allow / ask / deny + approval rows |
| steer | `IntentSteer`, read under the message-list lock |
| follow-up queue | `queue[threadID]`, drained by `finish` |
| microcompaction | old tool results degraded, then old turns dropped |
| AGENTS.md | read from the workspace into the system prompt |
| hooks | PreToolUse / PostToolUse emitted to runtime plugins |
| subagents | `agent_task`, read-only nested loop with usage |
| plan approval | `submit_plan` + `PlanRequest`, approve leaves plan mode |
| structured questions | `ask_user` + `QuestionRequest` / `QuestionResponse` |
| subagent channels | `SubagentSession` transcript + dock tabs + cancel |
| snapshots | `Engine.Snapshot` for in-process streaming |

Not replicated: provider-specific prompt caching, model-side tokenizers,
interactive terminal sessions, MCP and skills registries. Those are extension
points, not part of the loop.

---

## 11. Invariants

1. A run is the only writer of its live message; the store is written before
   the snapshot is published as complete.
2. The steer flag and the message list are read under one lock.
3. A tool call and its result are always persisted together enough for a later
   provider request to form a valid chain; compaction never separates them.
4. Permission decisions read the tool contract, never the tool name.
5. Cancellation keeps the partial reply and marks the run cancelled; it does
   not delete messages.
6. The engine has no UI dependency; all redraws go through `Engine.Subscribe`.
7. Side threads are ordinary threads with `side = 1`; the loop treats them
   identically, and listings filter them out.
