// Thread Stats shows that runtime plugins can read app data through a
// permissioned host API, and contribute both a panel and a command.

function stats() {
  const all = host.threads.list();
  const active = all.filter((t) => !t.archived);
  const pinned = all.filter((t) => t.pinned);
  const messages = all.reduce((n, t) => n + t.messageCount, 0);
  return { all, active, pinned, messages };
}

host.ui.panel(
  { id: "stats", title: "Thread Stats", description: "Derived from the thread store" },
  () => {
    const s = stats();
    const recent = s.active.slice(0, 8);
    const children = [
      { type: "heading", text: "Thread Stats" },
      {
        type: "text",
        text:
          s.active.length +
          " active · " +
          s.pinned.length +
          " pinned · " +
          s.messages +
          " messages",
      },
      { type: "divider" },
      { type: "muted", text: "Most recently updated" },
    ];
    if (recent.length === 0) {
      children.push({ type: "muted", text: "No threads yet." });
    } else {
      for (const t of recent) {
        children.push({
          type: "text",
          text: "• " + t.title + "  (" + t.messageCount + ")",
        });
      }
    }
    return { type: "column", gap: 8, padding: 8, children };
  },
);

host.commands.register("summary", "Thread Stats: summary", () => {
  const s = stats();
  return (
    s.all.length +
    " threads (" +
    s.active.length +
    " active, " +
    s.pinned.length +
    " pinned), " +
    s.messages +
    " messages."
  );
});
