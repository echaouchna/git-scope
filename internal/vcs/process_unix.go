//go:build !windows

package vcs

import (
	"os/exec"
	"syscall"
)

// isolateProcess gives the command its own process group, so that cancelling
// it also stops helpers it started, such as ssh. They are asked to stop, which
// lets git remove its lock files.
func isolateProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
}

// killProcess ends whatever is left of a cancelled command.
func killProcess(cmd *exec.Cmd) {
	if cmd.Process != nil && cmd.SysProcAttr != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
