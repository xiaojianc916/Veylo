//go:build windows

package tools

import (
	"os/exec"
	"strconv"
	"syscall"
)

// configureProcess puts the child in its own process group so a background
// stop can kill the interpreter and every process it spawned, not just the
// shell itself.
func configureProcess(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	// CREATE_NEW_PROCESS_GROUP lets Stop signal the tree; CREATE_NO_WINDOW
	// keeps a background command from flashing a console in a GUI app.
	cmd.SysProcAttr.CreationFlags |= 0x00000200 | 0x08000000
}

// terminateProcess kills the whole tree. taskkill is used because Go's
// Process.Kill only reaches the direct child, and a shell command usually
// spawns grandchildren.
func terminateProcess(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	_ = cmd.Process.Kill()
}
