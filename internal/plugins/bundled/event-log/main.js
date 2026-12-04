// Event Log hooks the app's runtime events and persists them per plugin.
// It runs after message.user, thread.created and run.completed.

function readLog() {
  try {
    const data = JSON.parse(host.storage.get("events", "[]"));
    return Array.isArray(data) ? data : [];
  } catch (_) {
    return [];
  }
}

host.events.on("run.completed", (e) => {
  const log = readLog();
  log.unshift({
    at: new Date().toISOString(),
    thread: (e && (e.threadTitle || e.threadID)) || "unknown",
    status: (e && e.status) || "completed",
  });
  host.storage.set("events", JSON.stringify(log.slice(0, 20)));
});

host.events.on("message.user", (e) => {
  const log = readLog();
  log.unshift({
    at: new Date().toISOString(),
    thread: (e && (e.threadTitle || e.threadID)) || "unknown",
    status: "user message",
  });
  host.storage.set("events", JSON.stringify(log.slice(0, 20)));
});

host.ui.panel(
  { id: "log", title: "Event Log", description: "Recent run and message events" },
  () => {
    const log = readLog();
    const children = [
      { type: "heading", text: "Event Log" },
      { type: "muted", text: "The last 20 events this plugin observed." },
      { type: "divider" },
    ];
    if (log.length === 0) {
      children.push({ type: "muted", text: "No events yet. Send a message." });
    } else {
      for (const e of log) {
        children.push({
          type: "text",
          text: e.at.replace("T", " ").slice(0, 19) + "  " + e.thread + " — " + e.status,
        });
      }
    }
    return { type: "column", gap: 6, padding: 8, children };
  },
);
