//go:build !windows

package sitecheck

import (
	"os/exec"
	"syscall"
)

// killTogether starts a program in a process group of its own, and kills the whole group with it.
func killTogether(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
