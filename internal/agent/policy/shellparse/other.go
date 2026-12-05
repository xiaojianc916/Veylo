package shellparse

import (
	"strings"

	"poietica/internal/agent/tool"
)

// analyzePowerShell is the conservative fallback analyzer. A PowerShell AST
// helper process is the preferred path; until it is verified on every target
// platform, anything that can hide code is marked Dynamic.
func analyzePowerShell(script string) Result {
	var r Result
	lower := strings.ToLower(script)
	dynamicMarkers := []string{
		"$(", "@(", "{", "&", "iex", "invoke-expression",
		"-encodedcommand", "start-process", "invoke-command", ">",
	}
	for _, marker := range dynamicMarkers {
		if strings.Contains(lower, marker) {
			r.Dynamic = true
			r.Reasons = append(r.Reasons, "PowerShell construct "+marker+" cannot be judged statically")
		}
	}
	parts := splitCommands(script, ";|&\n")
	for _, part := range parts {
		argv := splitFields(part)
		if len(argv) == 0 {
			continue
		}
		argv[0] = normalizePSCommand(argv[0])
		readOnly := isReadOnlyCmdlet(argv[0])
		cmd := Command{Argv: argv, ReadOnly: readOnly && !r.Dynamic, Dynamic: r.Dynamic}
		if r.Dynamic {
			cmd.Reason = strings.Join(r.Reasons, "; ")
		}
		r.Commands = append(r.Commands, cmd)
		r.Targets = append(r.Targets, tool.Target{
			Kind: tool.TargetCommand, Value: strings.Join(argv, " "), Argv: argv,
			Dynamic: cmd.Dynamic, ReadOnly: cmd.ReadOnly,
		})
	}
	return r
}

// normalizePSCommand lowercases and expands common aliases, so rules written
// either way match.
func normalizePSCommand(name string) string {
	switch strings.ToLower(name) {
	case "ls", "dir", "gci":
		return "Get-ChildItem"
	case "cat", "gc", "type":
		return "Get-Content"
	case "rm", "del", "ri", "erase":
		return "Remove-Item"
	case "cp", "copy", "ci":
		return "Copy-Item"
	case "mv", "move", "mi":
		return "Move-Item"
	case "echo", "write":
		return "Write-Output"
	}
	return name
}

// isReadOnlyCmdlet classifies by the approved verb.
func isReadOnlyCmdlet(name string) bool {
	lower := strings.ToLower(name)
	readVerbs := []string{"get-", "test-", "select-", "measure-", "format-", "where-", "sort-", "group-", "compare-", "find-"}
	for _, verb := range readVerbs {
		if strings.HasPrefix(lower, verb) {
			return true
		}
	}
	return false
}

// splitCommands splits a script on separators outside quotes.
func splitCommands(script string, separators string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	for _, r := range script {
		switch {
		case quote != 0:
			cur.WriteRune(r)
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
			cur.WriteRune(r)
		case strings.ContainsRune(separators, r):
			if strings.TrimSpace(cur.String()) != "" {
				out = append(out, cur.String())
			}
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if strings.TrimSpace(cur.String()) != "" {
		out = append(out, cur.String())
	}
	return out
}

// splitFields splits on whitespace outside quotes and removes the quotes.
func splitFields(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t' || r == '\r':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// analyzeCmd handles cmd.exe. Only simple commands are understood; any
// metacharacter makes the whole script Dynamic.
func analyzeCmd(script string) Result {
	var r Result
	lower := strings.ToLower(script)
	for _, marker := range []string{"&", "|", "^", "%", "!"} {
		if strings.Contains(lower, marker) {
			r.Dynamic = true
			r.Reasons = append(r.Reasons, "cmd metacharacter "+marker+" makes the command dynamic")
		}
	}
	argv := splitFields(script)
	if len(argv) > 0 {
		readOnly := isReadOnlyCmd(argv[0])
		r.Commands = append(r.Commands, Command{
			Argv: argv, Dynamic: r.Dynamic, ReadOnly: readOnly && !r.Dynamic,
			Reason: strings.Join(r.Reasons, "; "),
		})
		r.Targets = append(r.Targets, tool.Target{
			Kind: tool.TargetCommand, Value: strings.Join(argv, " "), Argv: argv,
			Dynamic: r.Dynamic, ReadOnly: readOnly && !r.Dynamic,
		})
	}
	return r
}

// isReadOnlyCmd classifies the handful of read-only cmd builtins.
func isReadOnlyCmd(name string) bool {
	switch strings.ToLower(name) {
	case "dir", "type", "echo", "where", "ver", "vol", "findstr", "more":
		return true
	}
	return false
}
