package core

import (
	"fmt"
	"strings"
)

// RenderCompaction is the message a compaction is replayed as. It keeps the
// prose summary, then the user's own messages and the file lists the carry
// preserved, so a continuing model still knows why the work started and what
// it already touched.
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

// CompactionMessage wraps a compaction for the model-visible history.
func CompactionMessage(summary string, carry CompactCarry) Message {
	return Message{
		Role:  RoleSystem,
		Parts: []Part{{Kind: PartText, Text: RenderCompaction(summary, carry)}},
	}
}
