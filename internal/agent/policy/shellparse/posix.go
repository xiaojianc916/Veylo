package shellparse

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"poietica/internal/agent/tool"
)

// analyzePOSIX parses script with a real bash grammar and walks every simple
// command, including those inside pipelines, substitutions and compound
// statements.
func analyzePOSIX(script string) Result {
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
	file, err := parser.Parse(strings.NewReader(script), "cmd")
	if err != nil {
		return Result{Dynamic: true, Reasons: []string{"the command could not be parsed"}}
	}
	var r Result
	syntax.Walk(file, func(node syntax.Node) bool {
		stmt, ok := node.(*syntax.Stmt)
		if !ok {
			return true
		}
		analyzeStmt(stmt, &r)
		return true
	})
	return r
}

// analyzeStmt handles one statement: its redirections and, when it is a simple
// command, its argv.
func analyzeStmt(stmt *syntax.Stmt, r *Result) {
	heredoc := false
	for _, redir := range stmt.Redirs {
		switch redir.Op {
		case syntax.RdrOut, syntax.AppOut, syntax.RdrAll, syntax.AppAll, syntax.RdrClob, syntax.AppClob:
			if word, ok := wordLiteral(redir.Word); ok {
				r.Writes = append(r.Writes, word)
				r.Targets = append(r.Targets, tool.Target{Kind: tool.TargetPath, Value: word})
			} else {
				r.Dynamic = true
				r.Reasons = append(r.Reasons, "a redirection target is not a literal")
				r.Targets = append(r.Targets, tool.Target{Kind: tool.TargetPath, Dynamic: true})
			}
		case syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
			heredoc = true
		}
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok {
		return
	}
	argv, dynamic, reason := callArgv(call)
	if len(argv) == 0 && !dynamic {
		return // a bare variable assignment has no effect to police here
	}
	if reason != "" {
		r.Dynamic = true
		r.Reasons = append(r.Reasons, reason)
	}
	envDynamic := sensitiveAssignments(call.Assigns)
	if envDynamic != "" {
		dynamic = true
		r.Dynamic = true
		r.Reasons = append(r.Reasons, envDynamic)
	}
	// A here-document fed to an interpreter is code the parser cannot see.
	if heredoc && isInterpreter(argv) {
		dynamic = true
		r.Dynamic = true
		r.Reasons = append(r.Reasons, "a here-document is fed to an interpreter")
	}

	// Wrappers and -c literals are peeled until the real command remains.
	argv, inner, dynamic, reason := unwrap(argv, dynamic)
	if reason != "" {
		r.Reasons = append(r.Reasons, reason)
	}
	if inner != "" {
		merge(r, analyzePOSIX(inner))
	}
	if len(argv) == 0 {
		if dynamic {
			r.Dynamic = true
			r.Commands = append(r.Commands, Command{Dynamic: true, Reason: reason})
		}
		return
	}
	if dangerous := dangerousArgs(argv); dangerous != "" {
		dynamic = true
		r.Reasons = append(r.Reasons, dangerous)
	}
	if strings.ContainsAny(argv[0], "/\\") {
		dynamic = true
		r.Reasons = append(r.Reasons, "the command is a path, not a known program")
	}
	if dynamic {
		r.Dynamic = true
	}
	readOnly := !dynamic && readOnlyArgv(argv)
	cmd := Command{Argv: argv, Dynamic: dynamic, ReadOnly: readOnly, Reason: reason}
	r.Commands = append(r.Commands, cmd)
	r.Targets = append(r.Targets, tool.Target{
		Kind:     tool.TargetCommand,
		Value:    strings.Join(argv, " "),
		Argv:     argv,
		Dynamic:  dynamic,
		ReadOnly: readOnly,
	})
}

// callArgv extracts the words of a call. A non-literal word (a parameter, a
// substitution, an arithmetic expansion) makes the command dynamic and leaves
// the literal prefix for diagnostics.
func callArgv(call *syntax.CallExpr) (argv []string, dynamic bool, reason string) {
	for _, word := range call.Args {
		lit, ok := wordLiteral(word)
		if !ok {
			dynamic = true
			reason = "a word is not a literal"
			continue
		}
		argv = append(argv, lit)
	}
	return argv, dynamic, reason
}

// wordLiteral returns the literal text of a word, or false when any part is an
// expansion.
func wordLiteral(w *syntax.Word) (string, bool) {
	if w == nil {
		return "", false
	}
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, inner := range p.Parts {
				lit, ok := partLiteral(inner)
				if !ok {
					return "", false
				}
				b.WriteString(lit)
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}

// partLiteral handles the parts that may appear inside double quotes.
func partLiteral(part syntax.WordPart) (string, bool) {
	switch p := part.(type) {
	case *syntax.Lit:
		return p.Value, true
	case *syntax.SglQuoted:
		return p.Value, true
	case *syntax.DblQuoted:
		var b strings.Builder
		for _, inner := range p.Parts {
			lit, ok := partLiteral(inner)
			if !ok {
				return "", false
			}
			b.WriteString(lit)
		}
		return b.String(), true
	}
	return "", false
}

// sensitiveAssignments reports an environment assignment prefix that changes
// how a command resolves.
func sensitiveAssignments(assigns []*syntax.Assign) string {
	for _, a := range assigns {
		if a.Name == nil {
			continue
		}
		name := a.Name.Value
		switch {
		case name == "PATH", name == "PAGER", name == "EDITOR", name == "VISUAL":
			return "an environment assignment changes command resolution"
		case strings.HasPrefix(name, "LD_"), strings.HasPrefix(name, "DYLD_"), strings.HasPrefix(name, "GIT_"):
			return "an environment assignment changes command behaviour"
		}
	}
	return ""
}

// isInterpreter reports whether argv runs a shell that reads code from stdin.
func isInterpreter(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	switch argv[0] {
	case "bash", "sh", "zsh", "dash", "ksh", "fish", "python", "python3", "node", "perl", "ruby", "pwsh", "powershell":
		return true
	}
	return false
}

// unwrap peels known wrappers and -c literals. It returns the remaining argv,
// an inner script to analyze recursively, whether the result is dynamic, and a
// reason.
func unwrap(argv []string, dynamic bool) ([]string, string, bool, string) {
	for len(argv) > 0 {
		switch argv[0] {
		case "sudo":
			argv = dropOptions(argv[1:])
			continue
		case "env":
			rest := argv[1:]
			for len(rest) > 0 && (strings.Contains(rest[0], "=") || strings.HasPrefix(rest[0], "-")) {
				rest = rest[1:]
			}
			argv = rest
			continue
		case "nice", "nohup", "time", "command":
			argv = dropOptions(argv[1:])
			continue
		case "timeout":
			rest := dropOptions(argv[1:])
			if len(rest) > 1 {
				argv = rest[1:] // drop the duration
			} else {
				argv = rest
			}
			continue
		case "xargs":
			rest := dropOptions(argv[1:])
			if len(rest) == 0 {
				return nil, "", true, "xargs without a command"
			}
			// xargs feeds unknown input to the command, so its arguments are
			// not knowable statically.
			return rest, "", true, "xargs appends input to the command"
		case "eval", "source", ".":
			return nil, "", true, "eval and source run code that is not visible"
		case "bash", "sh", "zsh", "dash", "ksh":
			if len(argv) >= 3 && argv[1] == "-c" {
				return nil, argv[2], false, ""
			}
			return argv, "", false, ""
		}
		break
	}
	// A command whose name is not a literal cannot be resolved.
	return argv, "", dynamic, ""
}

// dropOptions removes leading options from rest.
func dropOptions(rest []string) []string {
	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		rest = rest[1:]
	}
	return rest
}
