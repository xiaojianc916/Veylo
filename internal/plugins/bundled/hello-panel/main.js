// Hello Panel demonstrates the runtime plugin surface without a rebuild:
// a declarative native panel, host-held inputs, actions and plugin storage.

host.ui.panel(
  { id: "hello", title: "Hello Panel", description: "A panel written in JavaScript" },
  (inputs) => {
    const name = (inputs && inputs.name) || host.storage.get("name", "");
    return {
      type: "column",
      gap: 12,
      padding: 8,
      children: [
        { type: "heading", text: "Hello from a runtime plugin" },
        {
          type: "muted",
          text: "This tree is rendered by MyGo Native UI. The script is loaded from disk at runtime.",
        },
        { type: "divider" },
        { type: "text", text: "Your name", bold: true },
        {
          type: "input",
          id: "name",
          placeholder: "Ada Lovelace",
          value: name,
        },
        {
          type: "row",
          gap: 8,
          children: [
            { type: "primary_button", text: "Save greeting", action: "save" },
            { type: "button", text: "Forget", action: "forget" },
          ],
        },
        {
          type: "muted",
          text: name ? "Saved: Hello, " + name + "!" : "Nothing saved yet.",
        },
      ],
    };
  },
);

host.actions.register("save", ({ inputs }) => {
  host.storage.set("name", (inputs && inputs.name) || "");
  host.notify("Hello Panel", "Greeting saved for " + ((inputs && inputs.name) || "nobody"));
});

host.actions.register("forget", () => {
  host.storage.remove("name");
});
