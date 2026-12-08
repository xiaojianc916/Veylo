package shellparse

import (
	"runtime"
	"strings"

	"veylo/internal/agent/tool"
)

// analyzePowerShell is the fallback: when the AST helper is unavailable or
// cannot parse the script, anything that can hide code is marked Dynamic.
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
		argv := normalizeArgv(splitFields(part))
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

// normalizePSCommand expands common aliases, so rules written either way match.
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
	case "?":
		return "Where-Object"
	case "%":
		return "ForEach-Object"
	case "select":
		return "Select-Object"
	case "sort":
		return "Sort-Object"
	case "measure":
		return "Measure-Object"
	case "group":
		return "Group-Object"
	case "compare":
		return "Compare-Object"
	case "sls":
		return "Select-String"
	case "ft":
		return "Format-Table"
	case "fl":
		return "Format-List"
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

// splitFields splits on unquoted whitespace, dropping the quote characters.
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
	argv := normalizeArgv(splitFields(script))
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

func isReadOnlyCmd(name string) bool {
	switch strings.ToLower(name) {
	case "dir", "type", "echo", "where", "ver", "vol", "findstr", "more":
		return true
	}
	return false
}

// normalizeArgv applies Windows process-name rules: the extension is optional
// and the comparison is case-insensitive, so shell(Get-ChildItem *) matches
// Get-ChildItem.exe typed either way. Other dialects are untouched.
func normalizeArgv(argv []string) []string {
	if runtime.GOOS != "windows" || len(argv) == 0 {
		return argv
	}
	out := append([]string(nil), argv...)
	name := strings.ToLower(out[0])
	for _, suffix := range []string{".exe", ".cmd", ".bat", ".com"} {
		if strings.HasSuffix(name, suffix) && len(name) > len(suffix) {
			name = name[:len(name)-len(suffix)]
			break
		}
	}
	out[0] = name
	// A drive path or UNC name compares with either separator.
	for i := 1; i < len(out); i++ {
		if strings.ContainsAny(out[i], "/\\") && !strings.HasPrefix(out[i], "-") {
			out[i] = strings.ReplaceAll(out[i], "\\", "/")
		}
	}
	return out
}
