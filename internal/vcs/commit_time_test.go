package vcs

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/echaouchna/git-scope/internal/testrepo"
)

func TestGitCommitTime(t *testing.T) {
	testrepo.Setup(t)
	main := filepath.Join(testrepo.Dir(t), "main")
	testrepo.Git(t, main)
	t.Setenv("GIT_COMMITTER_DATE", "2001-02-03T04:05:06+02:00")
	testrepo.Commit(t, main, "file", "two\n", "old > commit 1 2 3")
	linked := filepath.Join(filepath.Dir(main), "linked")
	testrepo.Run(t, main, "git", "worktree", "add", "-q", linked)
	id := strings.TrimSpace(testrepo.Run(t, main, "git", "rev-parse", "HEAD"))
	want := parseUnix(testrepo.Run(t, main, "git", "log", "-1", "--format=%ct"))

	for _, dir := range []string{main, linked} {
		if got, ok := looseCommitTime(dir, id); !ok || !got.Equal(want) {
			t.Errorf("loose commit in %s: %v, %v; want %v", dir, got, ok, want)
		}
	}
	testrepo.Run(t, main, "git", "gc", "-q")
	if _, ok := looseCommitTime(main, id); ok {
		t.Fatal("the commit should be packed now")
	}
	if got := gitCommitTime(main, id); !got.Equal(want) {
		t.Errorf("packed commit: %v, want %v", got, want)
	}
	if got := gitCommitTime(t.TempDir(), id); !got.Equal(want) {
		t.Errorf("a known commit should not be looked up again: %v", got)
	}
}
