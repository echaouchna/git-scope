//go:build !windows

package tui

import (
	"io/fs"
	"os"
	"os/exec"
	"strings"

	"mvdan.cc/sh/v3/shell"
)

// shellCommand runs a command line, then waits for enter.
func shellCommand(command string) *exec.Cmd {
	return exec.Command("sh", "-c", command+`; status=$?; printf '\n[exit %s] press enter to return ' "$status"; read -r _`)
}

func userShellBinary() string {
	if sh := strings.TrimSpace(os.Getenv("SHELL")); sh != "" {
		return sh
	}
	return "sh"
}

func isExecutable(info fs.FileInfo) bool {
	return info.Mode()&0o111 != 0
}

func editorFields(editor string) ([]string, error) {
	return shell.Fields(editor, nil)
}
