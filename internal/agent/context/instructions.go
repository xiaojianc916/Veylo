package context

import (
	"os"
	"path/filepath"
	"strings"
)

// InstructionFiles is the priority order ZCode uses. AGENTS.md wins over
// CLAUDE.md; the first match walking upward stops the search.
var InstructionFiles = []string{"AGENTS.md", "CLAUDE.md"}

const defaultInstructionBytes = 12 << 10

// ResolveInstructions finds the nearest project instruction file. Missing
// files are not an error: a workspace without instructions is normal.
func ResolveInstructions(startDir string, maxBytes int) UserInstructions {
	if maxBytes <= 0 {
		maxBytes = defaultInstructionBytes
	}
	dir, err := filepath.Abs(strings.TrimSpace(startDir))
	if err != nil || dir == "" {
		return UserInstructions{}
	}
	for {
		for _, name := range InstructionFiles {
			path := filepath.Join(dir, name)
			data, err := os.ReadFile(path)
			if err != nil || len(data) == 0 {
				continue
			}
			if len(data) > maxBytes {
				data = data[:maxBytes]
			}
			return UserInstructions{Path: path, Content: string(data), Bytes: len(data)}
		}
		// Stop after checking the project root.
		if isGitRoot(dir) {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return UserInstructions{}
}

func isGitRoot(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

// ProjectRoot walks up from startDir to the nearest directory containing
// .git, falling back to startDir.
func ProjectRoot(startDir string) string {
	dir, err := filepath.Abs(strings.TrimSpace(startDir))
	if err != nil || dir == "" {
		return startDir
	}
	for {
		if isGitRoot(dir) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return startDir
		}
		dir = parent
	}
}
