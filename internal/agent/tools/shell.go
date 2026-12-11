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
	"veylo/internal/agent/tasks"
	"veylo/internal/agent/tool"
)

const (
	// shellMaxInlineBytes is the inline result budget. The executor spills
	// anything larger to a file the model can page through.
	shellMaxInlineBytes = 30 << 10
	// shellCaptureBytes bounds what one shell call keeps in memory. Output
	// beyond it is dropped with a marker; everything below it reaches the
	// spiller whole.
	shellCaptureBytes   = 8 << 20
	shellDefaultTimeout = 120 * time.Second
	shellMaxTimeoutMS   = 600_000
)

type shellTool struct {
	// ps is the resident PowerShell AST helper; nil falls back to the
	// conservative tokenizer.
	ps shellparse.PowerShellParser
}

func (shellTool) Spec() tool.Spec {
	return tool.Spec{
		ID: "builtin/tools/shell", Title: "Shell", MaxEffects: tool.EffectExec | tool.EffectWrite, Untrusted: true,
		Description: "Executes a given shell command and returns its output.\n\n" +
			"- The working directory persists between commands, but shell state does not.\n" +
			"- Prefer the dedicated Read/Glob/Grep tools over cat/ls/grep.\n" +
			"- Set `run_in_background: true` for long-running commands; read the output later with TaskOutput.\n" +
			"- The optional `timeout` is in milliseconds (max 600000).",
		Schema: json.RawMessage(`{
			"type":"object","required":["command"],
			"properties":{
				"command":{"type":"string","minLength":1,"description":"The command to execute"},
				"timeout":{"type":"integer","minimum":1,"maximum":600000,"description":"Optional timeout in milliseconds (max 600000)"},
				"description":{"type":"string","description":"Clear, concise description of what this command does in active voice"},
				"run_in_background":{"type":"boolean","description":"Run the command in the background and return a task id"},
				"dialect":{"type":"string","enum":["posix","powershell","cmd"],"description":"Optional shell dialect override"}
			}
		}`),
		MaxOutput: shellMaxInlineBytes, Timeout: shellDefaultTimeout,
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
	command := aliasString(m, "command")
	if strings.TrimSpace(command) == "" {
		return tool.Plan{}, errors.New("command is required")
	}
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

func (t shellTool) Run(ctx context.Context, env tool.Env, call tool.Call, plan tool.Plan) (tool.Result, error) {
	m, _ := decodeArgs(call.Args)
	command := aliasString(m, "command")
	dialect, _ := shellparse.ParseDialect(plan.Dialect)
	path, args := shellCommand(dialect, command)
	timeout := timeoutFromArgs(m)
	if boolArg(m, "run_in_background", false) {
		return runInBackground(env, call, command, path, args)
	}

	var res tool.ShellResult
	if env.Shell != nil {
		out, err := env.Shell.Run(ctx, path, args, env.WorkspaceRoot, nil, timeout)
		if err != nil {
			if ctx.Err() != nil {
				return tool.ErrorResult("Cancelled."), nil
			}
			return tool.ErrorResult(fmt.Sprintf("Cannot run the command: %v", err)), nil
		}
		res = out
	} else {
		out, err := runCommandFallback(ctx, path, args, env.WorkspaceRoot, timeout)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return tool.ErrorResult(fmt.Sprintf("Command timed out after %d ms.", timeout.Milliseconds())), nil
			}
			if ctx.Err() != nil {
				return tool.ErrorResult("Cancelled."), nil
			}
			return tool.ErrorResult(fmt.Sprintf("Cannot run the command: %v", err)), nil
		}
		res = out
	}
	text := res.Stdout
	if res.Stderr != "" {
		text += "\n[stderr]\n" + res.Stderr
	}
	truncated := res.Truncated
	if len(text) > shellCaptureBytes {
		text = truncateBytes(text, shellCaptureBytes)
		truncated = true
	}
	if truncated {
		text += "\n[output truncated]"
	}
	text = fmt.Sprintf("[exit %d]\n%s", res.Code, text)
	if res.Code != 0 {
		return tool.Result{Content: []core.Part{{Kind: core.PartText, Text: text}}, IsError: true}, nil
	}
	return tool.TextResult(text), nil
}

// timeoutFromArgs reads the model's timeout in milliseconds. Values above the
// cap are clamped rather than rejected: the intent is clear.
func timeoutFromArgs(m map[string]any) time.Duration {
	ms := intArg(m, "timeout", 0)
	if ms <= 0 {
		return shellDefaultTimeout
	}
	if ms > shellMaxTimeoutMS {
		ms = shellMaxTimeoutMS
	}
	return time.Duration(ms) * time.Millisecond
}

// runInBackground starts a detached process, records it in the shared task
// registry and returns immediately. The turn may end; the process keeps
// running and its output file is what TaskOutput reads.
func runInBackground(env tool.Env, call tool.Call, command, path string, args []string) (tool.Result, error) {
	if env.Tasks == nil {
		return tool.ErrorResult("Background commands are not available in this session."), nil
	}
	title := command
	if m, err := decodeArgs(call.Args); err == nil {
		if value := stringArg(m, "description"); strings.TrimSpace(value) != "" {
			title = value
		}
	}
	task := env.Tasks.Create(tasks.KindShell, title, env.Session, call.ID)
	if err := os.MkdirAll(env.Tasks.Dir(), 0o755); err != nil {
		env.Tasks.Finish(task.ID, tasks.StatusFailed, -1, err)
		return tool.ErrorResult(fmt.Sprintf("Cannot create the task directory: %v", err)), nil
	}
	output, err := os.Create(task.Output)
	if err != nil {
		env.Tasks.Finish(task.ID, tasks.StatusFailed, -1, err)
		return tool.ErrorResult(fmt.Sprintf("Cannot create the task output file: %v", err)), nil
	}
	cmd := exec.Command(path, args...)
	cmd.Dir = env.WorkspaceRoot
	cmd.Env = childEnv()
	cmd.Stdout = output
	cmd.Stderr = output
	configureProcess(cmd)
	if err := cmd.Start(); err != nil {
		output.Close()
		env.Tasks.Finish(task.ID, tasks.StatusFailed, -1, err)
		return tool.ErrorResult(fmt.Sprintf("Cannot start the command: %v", err)), nil
	}
	env.Tasks.Attach(task.ID, func() bool {
		if cmd.Process == nil {
			return false
		}
		terminateProcess(cmd)
		return true
	})
	go func() {
		err := cmd.Wait()
		output.Close()
		status := tasks.StatusCompleted
		code := 0
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		if err != nil {
			status = tasks.StatusFailed
			if errors.Is(err, exec.ErrWaitDelay) {
				status = tasks.StatusCompleted
			}
		}
		env.Tasks.Finish(task.ID, status, code, nil)
	}()
	text := fmt.Sprintf("Command running in the background.\nTask ID: %s\nOutput file: %s\nUse TaskOutput to read its output, or TaskStop to terminate it.", task.ID, task.Output)
	display, _ := json.Marshal(map[string]any{"kind": "task", "taskId": task.ID, "output": task.Output, "status": "running"})
	return tool.Result{Content: []core.Part{{Kind: core.PartText, Text: text}}, Display: display}, nil
}

// runCommandFallback is the os/exec path used when the host supplies no
// process supervisor. It still enforces the timeout and captures both streams.
func runCommandFallback(ctx context.Context, path string, args []string, dir string, timeout time.Duration) (tool.ShellResult, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, path, args...)
	cmd.Dir = dir
	cmd.Env = childEnv()
	stdout := &capped{max: shellCaptureBytes}
	stderr := &capped{max: 1 << 20}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if runCtx.Err() == context.DeadlineExceeded {
		return tool.ShellResult{}, context.DeadlineExceeded
	}
	var res tool.ShellResult
	res.Stdout, res.Stderr, res.Truncated = stdout.String(), stderr.String(), stdout.Truncated()
	if cmd.ProcessState != nil {
		res.Code = cmd.ProcessState.ExitCode()
	}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return res, err
		}
	}
	return res, nil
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
