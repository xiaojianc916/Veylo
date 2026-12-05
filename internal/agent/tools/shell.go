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

	"poietica/internal/agent/core"
	"poietica/internal/agent/policy/shellparse"
	"poietica/internal/agent/tool"
)

// shellTool runs one command through the platform's shell.
type shellTool struct{}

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

// dialectFor chooses the dialect from the argument or the platform.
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

func (shellTool) Plan(_ context.Context, env tool.Env, args json.RawMessage) (tool.Plan, error) {
	m, err := decodeArgs(args)
	if err != nil {
		return tool.Plan{}, err
	}
	command := stringArg(m, "command")
	dialect := dialectFor(m)
	analysis := shellparse.Analyze(dialect, command)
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

	var cmd *exec.Cmd
	switch {
	case dialect == shellparse.PowerShell && runtime.GOOS == "windows":
		cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", command)
	case dialect == shellparse.Cmd && runtime.GOOS == "windows":
		cmd = exec.CommandContext(ctx, "cmd", "/c", command)
	default:
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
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
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	text := stdout.String()
	if s := stderr.String(); s != "" {
		text += "\n[stderr]\n" + s
	}
	if stdout.Truncated() {
		text += "\n[output truncated]"
	}
	text = fmt.Sprintf("[exit %d]\n%s", code, text)
	if code != 0 {
		return tool.Result{Content: []core.Part{{Kind: core.PartText, Text: text}}, IsError: true}, nil
	}
	return tool.TextResult(text), nil
}

// childEnv removes this app's credentials from the child environment.
func childEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(strings.ToUpper(name), "POIETICA_") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GIT_TERMINAL_PROMPT=0", "NO_COLOR=1")
}

// capped keeps at most max bytes.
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

// Truncated reports whether output was cut.
func (c *capped) Truncated() bool { return c.truncated }
