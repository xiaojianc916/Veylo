package compact

import (
	"fmt"
	"strings"

	"poietica/internal/agent/providers"
)

// Microcompact degrades old tool results in the provider-visible projection.
// It never touches the transcript: the original tool parts stay on disk and a
// later request can re-read them through the artifact path.
//
// The newest keep results stay verbatim; older ones become a placeholder that
// preserves the tool call id, tool name, original size, and artifact hint.
func Microcompact(messages []providers.Message, keep int) (out []providers.Message, cleared []string, kept []string) {
	if keep <= 0 {
		keep = 4
	}
	out = make([]providers.Message, len(messages))
	copy(out, messages)

	toolIndexes := make([]int, 0)
	for i, m := range out {
		if m.Role == "tool" {
			toolIndexes = append(toolIndexes, i)
		}
	}
	cut := len(toolIndexes) - keep
	for n, idx := range toolIndexes {
		m := out[idx]
		if n < cut && len(m.Content) > 400 {
			out[idx].Content = fmt.Sprintf(
				"[earlier tool output compacted: %s (%d bytes). The full output remains in the transcript/artifact.]",
				emptyName(m.Name), len(m.Content))
			cleared = append(cleared, m.ToolCallID)
		} else {
			kept = append(kept, m.ToolCallID)
		}
	}
	return out, cleared, kept
}

func emptyName(s string) string {
	if strings.TrimSpace(s) == "" {
		return "tool"
	}
	return s
}
