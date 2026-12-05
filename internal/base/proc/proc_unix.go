//go:build !windows

package proc

import (
	"os/exec"
	"strings"
	"syscall"
)

// prepare puts the child in its own process group so the whole tree can be
// signalled at once: shells, pipelines and their background jobs all inherit
// the group.
func prepare(cmd *exec.Cmd) (kill func(pid int) error, afterStart func(pid int) (func(), error), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return func(pid int) error {
		if pid <= 0 {
			return nil
		}
		return syscall.Kill(-pid, syscall.SIGKILL)
	}, nil, nil
}

// decodeOutput replaces invalid UTF-8 sequences; POSIX tools write bytes.
func decodeOutput(b []byte) string {
	return strings.ToValidUTF8(string(b), "\uFFFD")
}
