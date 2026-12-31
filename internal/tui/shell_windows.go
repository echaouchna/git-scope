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

// editorFields keeps backslashes, which a POSIX shell would take as escapes,
// except in single quotes, where it keeps them too.
func editorFields(editor string) ([]string, error) {
	var b strings.Builder
	var quote rune
	for _, r := range editor {
		switch {
		case r == quote:
			quote = 0
		case quote == 0 && (r == '\'' || r == '"'):
			quote = r
		case r == '\\' && quote != '\'':
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	return shell.Fields(b.String(), nil)
}
