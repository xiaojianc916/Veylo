package execution

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"poietica/internal/tools"
)

// Settled is the bounded, model-visible form of a tool result.
type Settled struct {
	Output       string
	Display      string
	ArtifactPath string
	Truncated    bool
	Size         int
}

// Settle bounds output. Oversized output is written to an artifact file and
// the model sees a preview plus the path; the transcript keeps the preview,
// not the whole body.
func Settle(tool tools.Tool, callID, output, artifactsDir string, defaultMax int) Settled {
	if defaultMax <= 0 {
		defaultMax = 48 << 10
	}
	max := tool.MaxOutput
	if max <= 0 {
		max = defaultMax
	}
	settled := Settled{Output: output, Display: displayText(tool.Name, output), Size: len(output)}
	if len(output) <= max {
		return settled
	}
	preview := limit(output, max)
	settled.Truncated = true
	settled.Output = preview + "\n… output truncated"
	if artifactsDir == "" {
		return settled
	}
	if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
		return settled
	}
	name := safeFile(callID)
	if name == "" {
		name = "output"
	}
	path := filepath.Join(artifactsDir, name+".txt")
	if err := os.WriteFile(path, []byte(output), 0o644); err != nil {
		return settled
	}
	settled.ArtifactPath = path
	settled.Output = preview + "\n… full output saved to " + path
	return settled
}

// displayText is a short human-facing summary; it never replaces the model
// content. The app can render richer cards from the tool name and input.
func displayText(name, output string) string {
	first := strings.TrimSpace(output)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	if len([]rune(first)) > 160 {
		first = string([]rune(first)[:160]) + "…"
	}
	if first == "" {
		return name
	}
	return first
}

func limit(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "")
}

func safeFile(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return '-'
	}, s)
	return strings.Trim(s, "-")
}

// ArtifactName returns the conventional artifact filename for a call.
func ArtifactName(callID string) string {
	name := safeFile(callID)
	if name == "" {
		name = "output"
	}
	return fmt.Sprintf("%s.txt", name)
}
