package prompt

import (
	"regexp"
	"strings"
)

// CompactSystemPrompt is the instruction for the model that summarizes old
// turns. It asks for the sections that a continuing agent actually needs, so
// compaction loses prose but keeps decisions, paths and constraints.
func CompactSystemPrompt() string {
	return strings.Join([]string{
		"Summarize the conversation below so another model can continue the work without seeing it.",
		"",
		"Use this structure:",
		"1. Primary request and intent — what the user asked for, in their own terms.",
		"2. Key technical concepts — the stack, constraints and conventions that matter.",
		"3. Files and code — exact paths and the changes made or still needed.",
		"4. Errors and fixes — what failed and why, including any user correction.",
		"5. Problem solving — decisions and their reasons, alternatives rejected.",
		"6. User messages — every instruction or preference that is still binding.",
		"7. Pending tasks and current work — what is unfinished and its exact state.",
		"8. Next step — the one action that should happen next, with file paths.",
		"",
		"Rules:",
		"- Do not invent facts. If a tool result was truncated or a step failed, say so.",
		"- Keep exact file paths, command names, error strings and API names.",
		"- Drop greetings, acknowledgements and repeated text.",
		"- Put the summary inside <summary>...</summary>. Any reasoning goes in <analysis>, which is discarded.",
	}, "\n")
}

// CleanSummary strips the model's analysis and unwraps the summary tags. It
// never returns an empty string when the model produced content outside the
// tags: a chatty summary is better than losing the turn.
func CleanSummary(text string) string {
	// Compiled here rather than in a package var: the architecture check
	// forbids new package-level state, and compaction is rare enough that the
	// compile cost disappears.
	text = regexp.MustCompile(`(?is)<analysis>.*?</analysis>`).ReplaceAllString(text, "")
	if match := regexp.MustCompile(`(?is)<summary>(.*?)</summary>`).FindStringSubmatch(text); len(match) > 1 {
		text = match[1]
	}
	text = strings.ReplaceAll(text, "<summary>", "")
	text = strings.ReplaceAll(text, "</summary>", "")
	return strings.TrimSpace(text)
}
