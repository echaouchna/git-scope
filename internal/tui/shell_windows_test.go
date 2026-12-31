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
	for editor, want := range map[string]string{
		`"C:\Program Files\Editor\ed.exe" --wait`: `C:\Program Files\Editor\ed.exe`,
		`'C:\Program Files\Editor\ed.exe' --wait`: `C:\Program Files\Editor\ed.exe`,
		`"C:\it's\ed.exe" --wait`:                 `C:\it's\ed.exe`,
		`C:\Editor\ed.exe --wait`:                 `C:\Editor\ed.exe`,
	} {
		argv, err := editorFields(editor)
		if err != nil || !slices.Equal(argv, []string{want, "--wait"}) {
			t.Errorf("editorFields(%s) = %q, %v", editor, argv, err)
		}
	}
}
