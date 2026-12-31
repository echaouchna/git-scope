//go:build windows

package tui

import (
	"slices"
	"strings"
	"testing"
)

func TestWindowsShell(t *testing.T) {
	cmd := shellCommand(`echo "trunk()" && echo second`)
	cmd.Stdin = strings.NewReader("\r\n")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), `"trunk()"`) || !strings.Contains(string(out), "second") {
		t.Fatalf("%v\n%s", err, out)
	}
	if !slices.ContainsFunc(listAvailableBinaries(), func(s string) bool { return strings.EqualFold(s, "cmd.exe") }) {
		t.Error("cmd.exe is not listed")
	}
	argv, err := editorFields(`"C:\Program Files\Editor\ed.exe" --wait`)
	if err != nil || !slices.Equal(argv, []string{`C:\Program Files\Editor\ed.exe`, "--wait"}) {
		t.Errorf("editor = %q, %v", argv, err)
	}
}
