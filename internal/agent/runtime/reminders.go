package runtime

import (
	"fmt"
	"strings"
)

// Reminder wraps hidden runtime context in the tag the model is instructed to
// recognize. Reminders are model-only messages, never user-authored facts.
func Reminder(kind, text string) string {
	var b strings.Builder
	b.WriteString("<system-reminder")
	if kind != "" {
		fmt.Fprintf(&b, " type=%q", kind)
	}
	b.WriteString(">\n")
	b.WriteString(text)
	b.WriteString("\n</system-reminder>")
	return b.String()
}

// TodoReminder nudges the model to keep the todo list current.
func TodoReminder(open, done int) string {
	if open == 0 {
		return ""
	}
	return Reminder("todo", fmt.Sprintf("%d todo item(s) are still open (%d completed). Update the todo list as work advances.", open, done))
}

// GoalReminder restates an open goal.
func GoalReminder(goal string) string {
	if strings.TrimSpace(goal) == "" {
		return ""
	}
	return Reminder("goal", "Open goal: "+goal)
}

// SubagentStallReminder reports a background child that has made no progress.
func SubagentStallReminder(description, duration, lastActivity string) string {
	return Reminder("background-agent-stall", fmt.Sprintf(
		"Background agent %q has made no progress for %s. Last activity: %s. "+
			"This is a status report, not a failure. If it is expected to take this long, do nothing. "+
			"Only stop it with task_stop when there is concrete evidence it is stuck.",
		description, duration, lastActivity))
}

// CompactReminder explains a compact boundary in the live transcript.
func CompactReminder(summary string) string {
	return Reminder("compact", "Earlier conversation was compacted. Summary:\n"+summary)
}
