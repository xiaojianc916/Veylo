// Word Count registers a real agent tool. Every run sees it in the tool list;
// because its safety is "read", Ask mode runs it without a permission prompt.

host.tools.register(
  {
    name: "word_count",
    description: "Count words and characters in a piece of text.",
    safety: "read",
    parameters: {
      type: "object",
      properties: {
        text: { type: "string", description: "Text to measure." },
      },
      required: ["text"],
      additionalProperties: false,
    },
  },
  (args) => {
    const text = String((args && args.text) || "");
    const trimmed = text.trim();
    const words = trimmed ? trimmed.split(/\s+/).length : 0;
    const lines = text ? text.split(/\r?\n/).length : 0;
    return "Words: " + words + ", characters: " + text.length + ", lines: " + lines;
  },
);

host.commands.register("demo", "Word Count: try the tool", () => {
  return "The word_count tool is available to the agent. Ask it to count the words in a reply.";
});
