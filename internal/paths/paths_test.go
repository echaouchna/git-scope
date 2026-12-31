package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	return home
}

func TestExpand(t *testing.T) {
	home := setHome(t)
	for in, want := range map[string]string{
		"~":      home,
		"~/code": filepath.Join(home, "code"),
		home:     home,
	} {
		if got := Expand(in); got != want {
			t.Errorf("Expand(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Expand("~other"); filepath.Base(got) != "~other" || !filepath.IsAbs(got) {
		t.Errorf("Expand(~other) = %q", got)
	}
}

func TestLocations(t *testing.T) {
	home := setHome(t)
	legacy := filepath.Join(home, ".config", "git-scope", "config.yml")
	if got := ConfigFile(); got != legacy {
		t.Errorf("without XDG: %s", got)
	}
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("XDG_CACHE_HOME", xdg)
	want := filepath.Join(xdg, "git-scope", "config.yml")
	if got := ConfigFile(); got != want {
		t.Errorf("with XDG: %s", got)
	}
	write(t, legacy, "")
	if got := ConfigFile(); got != legacy {
		t.Errorf("an existing config must still be found: %s", got)
	}
	write(t, want, "")
	if got := ConfigFile(); got != want {
		t.Errorf("both exist: %s", got)
	}
	if got, err := CacheDir(); err != nil || got != filepath.Join(xdg, "git-scope") {
		t.Errorf("CacheDir() = %s, %v", got, err)
	}
}

func TestWriteFileKeepsSymlinkAndMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs symlinks and Unix permissions")
	}
	dir := t.TempDir()
	target, link := filepath.Join(dir, "dotfiles", "config.yml"), filepath.Join(dir, "config.yml")
	write(t, target, "old")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if Resolve(link) != Resolve(target) {
		t.Error("a link and its target should resolve to the same path")
	}
	if err := WriteFile(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced")
	}
	data, _ := os.ReadFile(target)
	info, _ := os.Stat(target)
	if string(data) != "new" || info.Mode().Perm() != 0o600 {
		t.Errorf("target = %q with mode %v", data, info.Mode())
	}
	if entries, _ := os.ReadDir(filepath.Dir(target)); len(entries) != 1 {
		t.Errorf("temporary files left: %v", entries)
	}
}

func TestWriteFileCreatesTheTargetOfASymlink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "config.yml")
	if err := os.Symlink(filepath.Join("dotfiles", "config.yml"), link); err != nil {
		t.Skip("symlinks are not available")
	}
	if err := WriteFile(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "dotfiles", "config.yml")); err != nil || string(data) != "new" {
		t.Errorf("target = %q, %v", data, err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced")
	}
}
