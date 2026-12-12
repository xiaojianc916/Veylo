//go:build !windows

package proc

import (
	"os/exec"
	"strings"
	"syscall"
)

func prepare(cmd *exec.Cmd) (kill func(pid int) error, afterStart func(pid int) (func(), error), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return func(pid int) error {
		if pid <= 0 {
			return nil
		}
		return syscall.Kill(-pid, syscall.SIGKILL)
	}, nil, nil
}

func decodeOutput(b []byte) string {
	return strings.ToValidUTF8(string(b), "\uFFFD")
}
