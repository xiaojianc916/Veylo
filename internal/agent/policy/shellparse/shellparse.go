// Package shellparse analyses shell commands before permission is decided.
//
// POSIX shells are parsed with a real grammar (mvdan.cc/sh), so pipes, && and
// ||, subshells, command substitutions and compound commands all yield their
// simple commands. PowerShell and cmd use conservative tokenizers that mark
// anything they cannot reason about as Dynamic. A command analysis is not a
// sandbox: it exists so permission rules can match structured argv and so the
// UI can explain what will run.
package shellparse

import (
	"strings"

	"poietica/internal/agent/tool"
)

// Dialect selects the shell grammar.
type Dialect uint8

const (
	POSIX Dialect = iota
	PowerShell
	Cmd
)

// String names the dialect for the plan and for rule scoping.
func (d Dialect) String() string {
	switch d {
	case PowerShell:
		return "powershell"
	case Cmd:
		return "cmd"
	}
	return "posix"
}

// ParseDialect parses a dialect name.
func ParseDialect(s string) (Dialect, error) {
	switch s {
	case "", "posix", "bash", "sh":
		return POSIX, nil
	case "powershell", "pwsh", "ps":
		return PowerShell, nil
	case "cmd", "cmd.exe":
		return Cmd, nil
	}
	return POSIX, nil
}

// Command is one simple command found in the script.
type Command struct {
	Argv     []string
	Dynamic  bool
	ReadOnly bool
	// Reason explains a dynamic or read-only classification.
	Reason string
}

// Result is the analysis of one script.
type Result struct {
	Commands []Command
	// Targets are command targets plus write targets from redirections.
	Targets []tool.Target
	// Writes are paths the script provably writes, for the change tracker.
	Writes []string
	// Dynamic is true when any part of the script could not be determined.
	Dynamic bool
	// Reasons explain each dynamic classification.
	Reasons []string
}

// Analyze parses script in dialect.
func Analyze(dialect Dialect, script string) Result {
	switch dialect {
	case PowerShell:
		return analyzePowerShell(script)
	case Cmd:
		return analyzeCmd(script)
	}
	return analyzePOSIX(script)
}

// merge appends one result into another, deduplicating reasons.
func merge(dst *Result, src Result) {
	dst.Commands = append(dst.Commands, src.Commands...)
	dst.Targets = append(dst.Targets, src.Targets...)
	dst.Writes = append(dst.Writes, src.Writes...)
	dst.Dynamic = dst.Dynamic || src.Dynamic
	for _, r := range src.Reasons {
		if !contains(dst.Reasons, r) {
			dst.Reasons = append(dst.Reasons, r)
		}
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// level of read-only confidence for a simple command.
func readOnlyArgv(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	name := argv[0]
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		// A path to a program is not the program the whitelist knows.
		return false
	}
	switch name {
	case "ls", "cat", "head", "tail", "wc", "grep", "rg", "pwd", "echo", "printf", "stat", "file", "which", "whoami", "date":
		return true
	case "find":
		return !hasAny(argv, "-exec", "-execdir", "-delete", "-ok", "-okdir")
	case "sed":
		return !hasAny(argv, "-i", "--in-place")
	case "awk", "gawk":
		for _, arg := range argv {
			if strings.Contains(arg, "system(") || strings.Contains(arg, "|") {
				return false
			}
		}
		return true
	case "git":
		if len(argv) < 2 {
			return false
		}
		switch argv[1] {
		case "status", "log", "diff", "show", "branch", "rev-parse", "remote", "ls-files", "describe", "blame", "grep":
			return !hasAny(argv, "-c", "--exec", "-C")
		}
		return false
	case "tar":
		return !hasAny(argv, "--to-command")
	case "npm", "pnpm", "yarn", "bun":
		if len(argv) >= 2 && (argv[1] == "ls" || argv[1] == "list" || argv[1] == "why") {
			return true
		}
		return false
	case "go":
		if len(argv) >= 2 && (argv[1] == "version" || argv[1] == "env" || argv[1] == "list") {
			return true
		}
		return false
	}
	return false
}

func hasAny(argv []string, flags ...string) bool {
	for _, a := range argv {
		for _, f := range flags {
			if a == f || strings.HasPrefix(a, f+"=") {
				return true
			}
		}
	}
	return false
}

// dangerousArgs returns a reason when the command has arguments that make a
// static judgement unsafe.
func dangerousArgs(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	switch argv[0] {
	case "git":
		if hasAny(argv, "-c") {
			return "git -c runs configuration as code"
		}
	case "find":
		if hasAny(argv, "-exec", "-execdir", "-delete", "-ok", "-okdir") {
			return "find runs commands or deletes files"
		}
	case "sed":
		if hasAny(argv, "-i", "--in-place") {
			return "sed edits files in place"
		}
	case "awk", "gawk":
		for _, arg := range argv {
			if strings.Contains(arg, "system(") {
				return "awk calls system()"
			}
		}
	case "tar":
		if hasAny(argv, "--to-command") {
			return "tar runs a command on extraction"
		}
	case "rg":
		if hasAny(argv, "--pre") {
			return "rg runs a preprocessor"
		}
	}
	return ""
}
