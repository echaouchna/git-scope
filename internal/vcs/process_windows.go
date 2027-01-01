//go:build windows

package vcs

import "os/exec"

// isolateProcess keeps the default cancellation, which kills the process.
func isolateProcess(_ *exec.Cmd) {}

// killProcess does nothing, since cancelling has already killed the process.
func killProcess(_ *exec.Cmd) {}
