//go:build !windows

package shellparse

import "os/exec"

func hideWindow(*exec.Cmd) {}
