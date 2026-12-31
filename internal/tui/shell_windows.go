//go:build windows

package tui

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"mvdan.cc/sh/v3/shell"
)

// shellCommand runs a command line, then waits for a key. cmd.exe has its own
// quoting rules, so it gets the command line as it is.
func shellCommand(command string) *exec.Cmd {
	cmd := exec.Command(userShellBinary())
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /D /S /C "` + command + ` & echo. & pause"`}
	return cmd
}

func userShellBinary() string {
	if sh := strings.TrimSpace(os.Getenv("COMSPEC")); sh != "" {
		return sh
	}
	return "cmd.exe"
}

func isExecutable(info fs.FileInfo) bool {
	extensions := os.Getenv("PATHEXT")
	if extensions == "" {
		extensions = ".COM;.EXE;.BAT;.CMD"
	}
	ext := filepath.Ext(info.Name())
	return ext != "" && slices.Contains(strings.Split(strings.ToUpper(extensions), ";"), strings.ToUpper(ext))
}

// editorFields keeps backslashes, which a POSIX shell would take as escapes.
func editorFields(editor string) ([]string, error) {
	return shell.Fields(strings.ReplaceAll(editor, `\`, `\\`), nil)
}
