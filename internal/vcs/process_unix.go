//go:build !windows

package vcs

import (
	"os/exec"
	"syscall"
)

// isolateProcess gives the command its own process group, so that cancelling
// it also stops helpers it started, such as ssh.
func isolateProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
