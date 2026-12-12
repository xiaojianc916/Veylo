package core

import (
	"fmt"
	"strings"
)

func RenderCompaction(summary string, carry CompactCarry) string {
	var b strings.Builder
	b.WriteString("<conversation-summary>\nThe earlier part of this conversation was compacted. Summary:\n")
	b.WriteString(strings.TrimSpace(summary))
	b.WriteString("\n</conversation-summary>")
	if len(carry.UserMessages) > 0 {
		b.WriteString("\n\n<earlier-user-messages>\nThe user's messages from the compacted part, verbatim, oldest first:")
		for _, message := range carry.UserMessages {
			fmt.Fprintf(&b, "\n<message>\n%s\n</message>", message)
		}
		b.WriteString("\n</earlier-user-messages>")
	}
	if len(carry.FilesModified) > 0 {
		b.WriteString("\n\n<files-modified>\nFiles changed so far:")
		for _, path := range carry.FilesModified {
			fmt.Fprintf(&b, "\n%s", path)
		}
		b.WriteString("\n</files-modified>")
	}
	if len(carry.FilesRead) > 0 {
		b.WriteString("\n\n<files-read>\nFiles read:")
		for _, path := range carry.FilesRead {
			fmt.Fprintf(&b, "\n%s", path)
		}
		b.WriteString("\n</files-read>")
	}
	return b.String()
}

func CompactionMessage(summary string, carry CompactCarry) Message {
	return Message{
		Role:  RoleSystem,
		Parts: []Part{{Kind: PartText, Text: RenderCompaction(summary, carry)}},
	}
}

func RenderBranchSummary(summary string) string {
	var b strings.Builder
	b.WriteString("<abandoned-branch>\n")
	b.WriteString("A different branch of this conversation was abandoned at this point. What it did, kept because it may still matter:\n")
	b.WriteString(strings.TrimSpace(summary))
	b.WriteString("\n</abandoned-branch>")
	return b.String()
}

func BranchSummaryMessage(summary string) Message {
	return Message{
		Role:  RoleSystem,
		Parts: []Part{{Kind: PartText, Text: RenderBranchSummary(summary)}},
	}
}
