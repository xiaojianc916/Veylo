package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"veylo/internal/agent/core"
	"veylo/internal/agent/policy/shellparse"
	"veylo/internal/agent/tool"
)

type shellTool struct {
	// ps is the resident PowerShell AST helper; nil falls back to the
	// conservative tokenizer (plan 5.11).
	ps shellparse.PowerShellParser
}

func (shellTool) Spec() tool.Spec {
	return tool.Spec{
		ID: "builtin/tools/shell", Title: "Shell", MaxEffects: tool.EffectExec | tool.EffectWrite,
		Description: "Run a shell command in the workspace and return its output.",
		Schema: json.RawMessage(`{
			"type":"object","required":["command"],
			"properties":{
				"command":{"type":"string","minLength":1},
				"dialect":{"type":"string","enum":["posix","powershell","cmd"]}
			}
		}`),
		MaxOutput: 64 << 10, Timeout: 2 * time.Minute,
	}
}

func dialectFor(m map[string]any) shellparse.Dialect {
	if name := stringArg(m, "dialect"); name != "" {
		if d, err := shellparse.ParseDialect(name); err == nil {
			return d
		}
	}
	if runtime.GOOS == "windows" {
		return shellparse.PowerShell
	}
	return shellparse.POSIX
}

func (t shellTool) Plan(ctx context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	command := stringArg(m, "command")
	dialect := dialectFor(m)
	analysis := shellparse.AnalyzeContext(ctx, dialect, command, t.ps)
	effects := tool.EffectExec
	if len(analysis.Writes) > 0 {
		effects |= tool.EffectWrite
	}
	tracking := tool.Tracking{Level: tool.TrackingSnapshot}
	if len(analysis.Writes) > 0 {
		tracking = tool.Tracking{Level: tool.TrackingExact, Paths: analysis.Writes}
	}
	preview, _ := json.Marshal(map[string]string{"command": command, "dialect": dialect.String()})
	return tool.Plan{
		Effects:  effects,
		Targets:  analysis.Targets,
		Access:   []tool.Access{{Key: "shell", Exclusive: true}},
		Tracking: tracking,
		Dialect:  dialect.String(),
		Preview:  preview,
	}, nil
}

func (shellTool) Run(ctx context.Context, env tool.Env, call tool.Call, plan tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	command := stringArg(m, "command")
	dialect, _ := shellparse.ParseDialect(plan.Dialect)
	path, args := shellCommand(dialect, command)

	// The host runner is the production path: it kills the whole process tree,
	// strips this app's credentials and decodes Windows output. The fallback is
	// for tests that build an Env without a host.
	var res tool.ShellResult
	if env.Shell != nil {
		out, err := env.Shell.Run(ctx, path, args, env.WorkspaceRoot, nil, shellTool{}.Spec().Timeout)
		if err != nil {
			if ctx.Err() != nil {
				return tool.ErrorResult("Cancelled."), nil
			}
			return tool.ErrorResult(fmt.Sprintf("Cannot run the command: %v", err)), nil
		}
		res = out
	} else {
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Dir = env.WorkspaceRoot
		cmd.Env = childEnv()
		stdout := &capped{max: 64 << 10}
		stderr := &capped{max: 16 << 10}
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return tool.ErrorResult("Cancelled."), nil
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				return tool.ErrorResult(fmt.Sprintf("Cannot run the command: %v", err)), nil
			}
		}
		res.Stdout, res.Stderr, res.Truncated = stdout.String(), stderr.String(), stdout.Truncated()
		if cmd.ProcessState != nil {
			res.Code = cmd.ProcessState.ExitCode()
		}
	}
	text := res.Stdout
	if res.Stderr != "" {
		text += "\n[stderr]\n" + res.Stderr
	}
	if res.Truncated {
		text += "\n[output truncated]"
	}
	text = fmt.Sprintf("[exit %d]\n%s", res.Code, text)
	if res.Code != 0 {
		return tool.Result{Content: []core.Part{{Kind: core.PartText, Text: text}}, IsError: true}, nil
	}
	return tool.TextResult(text), nil
}

// shellCommand picks the interpreter. Windows prefers pwsh 7 and falls back to
// Windows PowerShell 5.1; a posix dialect uses bash when it is installed, which
// is what a Git Bash workspace expects.
func shellCommand(dialect shellparse.Dialect, command string) (string, []string) {
	switch {
	case dialect == shellparse.PowerShell && runtime.GOOS == "windows":
		path := "powershell"
		if found, err := exec.LookPath("pwsh"); err == nil {
			path = found
		}
		return path, []string{"-NoProfile", "-NonInteractive", "-Command", command}
	case dialect == shellparse.Cmd && runtime.GOOS == "windows":
		return "cmd", []string{"/c", command}
	}
	path := "sh"
	if found, err := exec.LookPath("bash"); err == nil {
		path = found
	}
	return path, []string{"-c", command}
}

// childEnv removes this app's credentials from the child environment.
func childEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(strings.ToUpper(name), "VEYLO_") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GIT_TERMINAL_PROMPT=0", "NO_COLOR=1")
}

type capped struct {
	max       int
	buf       []byte
	truncated bool
}

func (c *capped) Write(p []byte) (int, error) {
	orig := len(p)
	room := c.max - len(c.buf)
	if room <= 0 {
		c.truncated = true
		return orig, nil
	}
	if len(p) > room {
		c.truncated = true
		p = p[:room]
	}
	c.buf = append(c.buf, p...)
	return orig, nil
}

func (c *capped) String() string { return string(c.buf) }

func (c *capped) Truncated() bool { return c.truncated }
