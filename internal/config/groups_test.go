package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/echaouchna/git-scope/internal/testrepo"
)

func TestGroupRoots(t *testing.T) {
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	for _, name := range []string{"api", "personal/a", "personal/b"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	testrepo.Write(t, filepath.Join(dir, "personal", "file"), "")
	t.Setenv("CODE", dir)
	path := filepath.Join(dir, "config.yml")
	testrepo.Write(t, path, `groups:
  work: [$CODE/api]
  mine: [$CODE/personal/*, $CODE/api]
  typo: [$CODE/api, $CODE/apy]
  unset: [$GIT_SCOPE_UNSET/x]
  none: []
bookmarks: [$GIT_SCOPE_UNSET/x]
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := cfg.GroupRoots("mine"); err != nil || !slices.Equal(got, []string{
		filepath.Join(dir, "personal", "a"), filepath.Join(dir, "personal", "b"), filepath.Join(dir, "api"),
	}) {
		t.Errorf("mine = %v, %v", got, err)
	}
	for name, want := range map[string]string{"typo": "apy", "unset": "GIT_SCOPE_UNSET", "none": "empty", "nope": "work"} {
		if _, err := cfg.GroupRoots(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := cfg.Bookmarks[0]; got != "$GIT_SCOPE_UNSET/x" {
		t.Errorf("bookmark = %q", got)
	}
}
