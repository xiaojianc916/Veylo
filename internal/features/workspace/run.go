package workspace

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"veylo/internal/base/proc"
	"veylo/internal/kit/errs"
)

// CommandResult is one non-interactive command's output.
type CommandResult struct {
	Output    string
	ExitCode  int
	Truncated bool
}

// ErrUntrusted is returned when a command runs in a folder the user has not
// trusted. The view decides the wording.
var ErrUntrusted = errs.Newf(errs.ErrDenied, "workspace: folder is not trusted")

// RunCommand runs a command in a trusted workspace. An untrusted folder is
// refused: its configuration has not been reviewed, so executing there could
// run code the user never saw.
func (m *Module) RunCommand(ctx context.Context, ws Workspace, command string) (CommandResult, error) {
	if strings.TrimSpace(command) == "" {
		return CommandResult{}, errs.Newf(errs.ErrInvalid, "empty command")
	}
	if !ws.Trusted {
		return CommandResult{}, ErrUntrusted
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	path, args := shellCommand(command)
	res, err := proc.Run(runCtx, proc.Spec{
		Path: path, Args: args, Dir: ws.Root, Timeout: 2 * time.Minute,
		MaxOutput: 200 << 10,
	})
	if err != nil {
		return CommandResult{}, err
	}
	output := res.Stdout
	if s := strings.TrimSpace(res.Stderr); s != "" {
		if strings.TrimSpace(output) != "" {
			output += "\n"
		}
		output += "[stderr]\n" + res.Stderr
	}
	output = fmt.Sprintf("$ %s\n%s", command, output)
	return CommandResult{Output: output, ExitCode: res.ExitCode, Truncated: res.Truncated}, nil
}

// shellCommand picks the platform shell, mirroring the agent's shell tool.
func shellCommand(command string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", command}
	}
	return "sh", []string{"-c", command}
}
