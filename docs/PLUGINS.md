# Runtime plugins

Poietica loads plugins from `<data>/plugins/<id>/` at runtime. A plugin is a
`plugin.json` manifest plus a JavaScript entry executed in a fresh goja VM.
Nothing is compiled, linked or restarted: saving files and reloading (or the
two-second file watcher) installs the new code.

## Official built-in plugins

Some plugins are compiled into the binary and listed on the Plugins page under
**内置插件**. They need capabilities the sandbox deliberately withholds
(network, a local listener, the model list), so they are Go code, but they use
the same private `plugin_state` storage namespace and surface as plugins.

| ID | Name | Settings |
| --- | --- | --- |
| `workbuddy` | WorkBuddy 反向代理 | `/settings/proxy` |

See [WORKBUDDY.md](WORKBUDDY.md).

```
<data>/plugins/
  hello-panel/
    plugin.json
    main.js
```

The bundled examples are copied on first run and never overwritten.

---

## Manifest

```json
{
  "id": "thread-stats",
  "name": "Thread Stats",
  "version": "1.0.0",
  "description": "Counts threads and contributes a panel.",
  "author": "You",
  "entry": "main.js",
  "permissions": ["threads:read", "ui:panel", "ui:commands"],
  "safety": "read"
}
```

| Field | Required | Meaning |
| --- | --- | --- |
| `id` | yes | lowercase letters, digits, `.`, `_`, `-`; max 64 |
| `name` | no | display name, defaults to the id |
| `version` | no | display only, defaults to `0.1.0` |
| `entry` | no | relative JS path inside the plugin, defaults to `main.js` |
| `permissions` | no | whitelist; unknown names reject the manifest |
| `safety` | no | default safety for the plugin's agent tools: `read`, `write`, `shell` |

`entry` must stay inside the plugin directory; absolute paths and `..` are
rejected. Scripts are limited to 2 MB, the manifest to 64 KB.

### Permissions

| Permission | Unlocks |
| --- | --- |
| `threads:read` | `host.threads.list`, `host.threads.get` |
| `threads:create` | `host.threads.create` |
| `agent:send` | `host.threads.send` |
| `agent:tools` | `host.tools.register` |
| `ui:panel` | `host.ui.panel`, `host.actions.register` |
| `ui:commands` | `host.commands.register` |
| `storage` | `host.storage.*` |
| `notify` | `host.notify` |
| `events` | `host.events.on` |

Calling an API without its permission throws a `TypeError` and, during load,
marks the plugin as failed with the error shown in the Plugins page.

---

## Host API

The global `host` object is the only way out of the sandbox. There is no
`require`, no Node API, no filesystem and no network.

```js
host.version                  // 1 (panel schema version)
host.plugin                   // { id, name, version, dir }
host.log(...args)             // write to the app log
host.notify(title, body)      // desktop notification (needs notify)
```

### Threads

```js
host.threads.list()
// [{ id, title, workspace, pinned, archived, messageCount, preview, updatedAt }]

host.threads.get(threadID)
// thread object + messages: [{ id, role, text, createdAt }]

host.threads.create("Title")  // returns the thread
host.threads.send(threadID, "message") // starts or queues a run
```

### Storage

Per-plugin key/value strings, stored in SQLite. Values are isolated by plugin
id and survive reloads.

```js
host.storage.set("key", "value")
host.storage.get("key", "fallback") // fallback optional, null when absent
host.storage.remove("key")
```

### Agent tools

```js
host.tools.register(
  {
    name: "word_count",            // lowercase letters/digits/_ , 2-49 chars
    description: "Count words.",
    safety: "read",                // read | write | shell (defaults to manifest.safety)
    parameters: {
      type: "object",
      properties: { text: { type: "string" } },
      required: ["text"],
      additionalProperties: false
    }
  },
  (args) => "Words: " + String(args.text || "").trim().split(/\s+/).length
);
```

- The handler receives the parsed arguments object and returns a string.
- `read` tools are `readOnly` and Plan mode allows them; `write` tools map to a
  workspace edit (`Edit` posture auto-approves); `shell` tools are high risk.
- Tool calls are subject to the same permission pipeline and PreToolUse hooks
  as built-in tools.
- A handler has 15 seconds before goja interrupts it.

### Commands

```js
host.commands.register("summary", "Thread Stats: summary", () => {
  return host.threads.list().length + " threads";
});
```

Commands appear in the command palette (`Cmd/Ctrl+K`) and on the Plugins page.
The returned string is shown as the result.

### Panels and actions

```js
host.ui.panel({ id: "main", title: "My Panel", description: "..." }, (inputs) => ({
  type: "column",
  gap: 8,
  padding: 4,
  children: [
    { type: "heading", text: "Hello" },
    { type: "input", id: "name", placeholder: "Your name", value: inputs.name || "" },
    { type: "primary_button", text: "Save", action: "save" },
  ],
}));

host.actions.register("save", ({ inputs, panel }) => {
  host.storage.set("name", inputs.name || "");
});
```

`render(inputs)` runs on the UI thread with a 600 ms budget. Actions get
`{ panel, inputs }` and have 10 seconds. Inputs are kept by the host, keyed by
node id, and passed on the next render and to actions.

Panel nodes:

| `type` | Fields |
| --- | --- |
| `column`, `row` | `children`, `gap`, `padding`, `align` (`start`/`center`/`end`) |
| `text` | `text`, `bold`, `muted` |
| `heading` | `text` |
| `muted` | `text` |
| `button`, `primary_button` | `text`, `action` |
| `input` | `id`, `placeholder`, `value` |
| `code` | `text` |
| `divider`, `spacer` | |
| `badge` | `text` |
| `progress` | `level` (0–1 or 0–100) |

Trees are validated: depth ≤ 24, ≤ 800 nodes, text ≤ 20 000 characters per
node.

### Events and hooks

```js
host.events.on("message.user", (e) => host.log("sent", e.text));
host.events.on("run.completed", (e) => host.storage.set("last", e.status));

host.events.on("tool.before", (e) => {
  if (e.tool === "run_command" && /rm -rf/.test(e.arguments)) {
    return { deny: true, reason: "blocked by policy" };
  }
  return null; // or { arguments: "..." } to rewrite the call
});
host.events.on("tool.after", (e) => host.log(e.tool, e.result));
```

Events: `thread.created`, `message.user`, `message.assistant`, `run.completed`.
Hook payloads: `{ threadID, runID, callID, tool, arguments, safety }`, plus
`result`/`error` after execution. Hooks run with a 2 second budget and cannot
block the run beyond that.

---

## Loading, disabling, reloading

- The app scans plugin directories at startup; disabled plugins are listed but
  not evaluated.
- **Reload** on the Plugins page creates a new VM and re-registers everything.
  An old tool is removed from the registry before new ones are added.
- A polling watcher (2 s) reloads changed `plugin.json` or entry files, removes
  deleted plugins and picks up new directories.
- A load error leaves the plugin visible with its error text; fix the file and
  press Reload.

## Sandbox and limits

- goja only; no module loader, filesystem, network, timers or process access.
- Long-running calls are interrupted: load 4 s, commands/actions 10 s, tools
  15 s, panels 600 ms, hooks 2 s.
- The only state is the plugin's own storage and its in-memory globals; a reload
  starts fresh.
- Plugins cannot draw arbitrary pixels: panels are declarative trees rendered
  by the host with Native UI widgets.
