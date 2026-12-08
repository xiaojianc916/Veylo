package shellparse

import (
	"context"
	"strings"

	"veylo/internal/agent/tool"
)

// PowerShellTree is the helper's parse of one script: the simple commands it
// contains, their literal redirection targets, and whether an element could
// not be determined statically.
type PowerShellTree struct {
	Commands []PowerShellCommand
	// Errors are the parser's syntax errors. A script with errors falls back
	// to the conservative tokenizer, which marks it Dynamic.
	Errors []string
}

// PowerShellCommand is one simple command from the AST.
type PowerShellCommand struct {
	Argv    []string
	Writes  []string
	Dynamic bool
	Reason  string
}

// PowerShellParser is the resident PowerShell AST helper. A nil parser, a
// parser error, or a script the parser rejects falls back to the conservative
// tokenizer, which never under-reports a side effect.
type PowerShellParser interface {
	ParsePowerShell(ctx context.Context, script string) (PowerShellTree, error)
}

// AnalyzeContext is Analyze with an optional PowerShell parser. POSIX and cmd
// ignore the parser: their grammars are handled in-process.
func AnalyzeContext(ctx context.Context, dialect Dialect, script string, ps PowerShellParser) Result {
	if dialect != PowerShell {
		return Analyze(dialect, script)
	}
	if ps == nil {
		return analyzePowerShell(script)
	}
	tree, err := ps.ParsePowerShell(ctx, script)
	if err != nil || len(tree.Errors) > 0 {
		// The helper is a preference, not a dependency: an unavailable or
		// failing parser degrades to the conservative split.
		return analyzePowerShell(script)
	}
	return analyzePowerShellTree(tree)
}

// analyzePowerShellTree classifies the commands the AST found. The AST is
// better than the tokenizer at pipelines and quoting, but classification is
// the same policy: approved read verbs are read-only, aliases normalize, and
// anything the AST could not resolve is Dynamic.
func analyzePowerShellTree(tree PowerShellTree) Result {
	var r Result
	for _, c := range tree.Commands {
		argv := normalizeArgv(append([]string(nil), c.Argv...))
		if len(argv) == 0 {
			continue
		}
		argv[0] = normalizePSCommand(argv[0])
		readOnly := isReadOnlyCmdlet(argv[0]) && !c.Dynamic
		cmd := Command{Argv: argv, Dynamic: c.Dynamic, ReadOnly: readOnly, Reason: c.Reason}
		r.Commands = append(r.Commands, cmd)
		r.Targets = append(r.Targets, tool.Target{
			Kind: tool.TargetCommand, Value: strings.Join(argv, " "), Argv: argv,
			Dynamic: cmd.Dynamic, ReadOnly: cmd.ReadOnly,
		})
		if c.Dynamic {
			r.Dynamic = true
			if c.Reason != "" && !contains(r.Reasons, c.Reason) {
				r.Reasons = append(r.Reasons, c.Reason)
			}
		}
		for _, write := range c.Writes {
			r.Writes = append(r.Writes, write)
			r.Targets = append(r.Targets, tool.Target{Kind: tool.TargetPath, Value: write})
		}
	}
	return r
}
