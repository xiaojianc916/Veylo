// Package proc starts child processes the way the rest of the app needs them:
// as a tree that can be killed as a unit, with a closed stdin and a
// non-interactive environment, without this app's credentials, and with output
// that is decoded correctly on Windows.
//
// Shell tools, MCP servers and command hooks all go through this package, so
// the process rules exist once.
package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"veylo/internal/kit/errs"
)

// Spec describes one process.
type Spec struct {
	// Path is the executable, as the shell would resolve it.
	Path string
	Args []string
	// Dir is the working directory. Empty inherits.
	Dir string
	// Env is applied over the inherited environment.
	Env map[string]string
	// Stdin is written and then closed. Nil leaves an empty, closed stdin.
	Stdin []byte
	// KeepStdin leaves stdin open for an interactive child, such as an MCP
	// server speaking JSON-RPC. The caller writes through Stdin and closes it
	// with CloseStdin.
	KeepStdin bool
	// Timeout kills the tree after this long. Zero means no limit.
	Timeout time.Duration
	// MaxOutput caps each captured stream in bytes. Zero means 1 MiB.
	MaxOutput int64
	// StripEnv removes inherited variables by exact name. VEYLO_* is always
	// removed.
	StripEnv []string
}

// Result is what Run captured.
type Result struct {
	Stdout    string
	Stderr    string
	ExitCode  int
	Truncated bool
	Duration  time.Duration
}

// Process is a running child.
type Process struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	stderr    io.ReadCloser
	kill      func() error
	cleanup   func()
	waitOnce  sync.Once
	waitErr   error
	startedAt time.Time
}

// Start launches spec. The context kills the process tree when it ends; the
// caller must still call Wait (or use Run).
func Start(ctx context.Context, spec Spec) (*Process, error) {
	if spec.Path == "" {
		return nil, errs.Newf(errs.ErrInvalid, "proc: empty command")
	}
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = childEnv(spec)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("proc: stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("proc: stdout: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("proc: stderr: %w", err)
	}

	killTree, afterStart, err := prepare(cmd)
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("proc: start %s: %w", spec.Path, err)
	}
	p := &Process{cmd: cmd, stdin: stdin, stdout: stdout, stderr: stderr, startedAt: time.Now()}
	var cleanup func()
	if afterStart != nil {
		c, aerr := afterStart(cmd.Process.Pid)
		if c != nil {
			cleanup = c
		}
		// A job assignment failure is not fatal: the process still runs, it
		// just falls back to killing the root only. The platform hook still
		// returns a cleanup for whatever it created.
		_ = aerr
	}
	p.kill = func() error { return killTree(cmd.Process.Pid) }
	p.cleanup = cleanup

	switch {
	case spec.Stdin != nil:
		go func() {
			_, _ = stdin.Write(spec.Stdin)
			_ = stdin.Close()
		}()
	case spec.KeepStdin:
		// The caller owns the pipe.
	default:
		_ = stdin.Close()
	}

	if ctx != nil && ctx.Done() != nil {
		go func() {
			<-ctx.Done()
			_ = p.Kill()
		}()
	}
	return p, nil
}

// Stdin is the child's input.
func (p *Process) Stdin() io.Writer { return p.stdin }

// CloseStdin closes the child's input, which an interactive child sees as EOF.
func (p *Process) CloseStdin() error { return p.stdin.Close() }

// Stdout is the child's output.
func (p *Process) Stdout() io.Reader { return p.stdout }

// Stderr is the child's error stream.
func (p *Process) Stderr() io.Reader { return p.stderr }

// PID returns the child's process id.
func (p *Process) PID() int {
	if p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// Wait reaps the child. It is safe to call once; later calls return the same
// error. The process tree's remaining children are killed when the root exits,
// because the root's group or job dies with it.
func (p *Process) Wait() error {
	p.waitOnce.Do(func() {
		p.waitErr = p.cmd.Wait()
		if p.cleanup != nil {
			p.cleanup()
			p.cleanup = nil
		}
	})
	return p.waitErr
}

// Kill terminates the whole tree.
func (p *Process) Kill() error {
	if p.cmd.Process == nil {
		return nil
	}
	if p.kill != nil {
		if err := p.kill(); err == nil {
			return nil
		}
	}
	return p.cmd.Process.Kill()
}

// Run starts spec, captures bounded output and waits.
func Run(ctx context.Context, spec Spec) (Result, error) {
	max := spec.MaxOutput
	if max <= 0 {
		max = 1 << 20
	}
	if spec.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, spec.Timeout)
		defer cancel()
	}
	start := time.Now()
	p, err := Start(ctx, spec)
	if err != nil {
		return Result{ExitCode: -1, Duration: time.Since(start)}, err
	}
	outBuf := &capped{max: max}
	errBuf := &capped{max: max}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(outBuf, p.stdout) }()
	go func() { defer wg.Done(); _, _ = io.Copy(errBuf, p.stderr) }()
	waitErr := p.Wait()
	wg.Wait()

	res := Result{
		Stdout:    decodeOutput(outBuf.Bytes()),
		Stderr:    decodeOutput(errBuf.Bytes()),
		Truncated: outBuf.Truncated() || errBuf.Truncated(),
		Duration:  time.Since(start),
	}
	if p.cmd.ProcessState != nil {
		res.ExitCode = p.cmd.ProcessState.ExitCode()
	}
	if ctx.Err() == context.DeadlineExceeded {
		return res, errs.Newf(errs.ErrExpired, "proc: %s timed out after %s", spec.Path, spec.Timeout)
	}
	if ctx.Err() == context.Canceled {
		return res, errs.Newf(errs.ErrExpired, "proc: %s cancelled", spec.Path)
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			// A non-zero exit is a normal result for a command tool.
			return res, nil
		}
		return res, fmt.Errorf("proc: wait %s: %w", spec.Path, waitErr)
	}
	return res, nil
}

// childEnv builds the environment: inherited, minus secrets and the requested
// names, plus non-interactive defaults and spec.Env.
func childEnv(spec Spec) []string {
	drop := map[string]bool{"GIT_ASKPASS": true, "SSH_ASKPASS": true}
	for _, name := range spec.StripEnv {
		drop[strings.ToUpper(name)] = true
	}
	out := make([]string, 0, len(os.Environ())+8)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		if drop[upper] || strings.HasPrefix(upper, "VEYLO_") {
			continue
		}
		out = append(out, kv)
	}
	// Non-interactive defaults. They keep git, npm and similar tools from
	// waiting on a prompt that can never be answered.
	defaults := map[string]string{
		"GIT_TERMINAL_PROMPT": "0",
		"GCM_INTERACTIVE":     "Never",
		"NO_COLOR":            "1",
		"TERM":                "dumb",
	}
	if runtime.GOOS == "windows" {
		defaults["PYTHONIOENCODING"] = "utf-8:replace"
	}
	for k, v := range defaults {
		out = append(out, k+"="+v)
	}
	for k, v := range spec.Env {
		out = append(out, k+"="+v)
	}
	return out
}

// capped keeps at most max bytes but still consumes the stream, so the child
// never blocks on a full pipe.
type capped struct {
	mu        sync.Mutex
	buf       []byte
	max       int64
	truncated bool
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	orig := len(p)
	room := c.max - int64(len(c.buf))
	if room <= 0 {
		c.truncated = true
		return orig, nil
	}
	if int64(len(p)) > room {
		c.truncated = true
		p = p[:room]
	}
	c.buf = append(c.buf, p...)
	return orig, nil
}

func (c *capped) Bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.buf...)
}

func (c *capped) Truncated() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.truncated
}
