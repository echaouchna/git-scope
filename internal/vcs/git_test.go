package vcs

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/testrepo"
)

func gitRepo(dir string) model.Repo { return model.Repo{Name: "r", Path: dir, VCS: model.Git} }

func mustStatus(t *testing.T, repo model.Repo) model.RepoStatus {
	t.Helper()
	status, err := Status(repo)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	return status
}

func TestParseGitStatus(t *testing.T) {
	t.Parallel()

	got := parseGitStatus(strings.Join([]string{
		"# branch.oid abc",
		"# branch.head feature/x",
		"# branch.upstream origin/feature/x",
		"# branch.ab +3 -7",
		"# stash 2",
		"1 MM N... 100644 100644 100644 a a both sides",
		"1 .M N... 100644 100644 100644 a a unstaged",
		"2 R. N... 100644 100644 100644 a a R100 new\told",
		"u UU N... 100644 100644 100644 100644 a b c conflicted",
		"? untracked file",
		"! ignored",
		"",
	}, "\n"))
	want := model.RepoStatus{
		Commit: "abc", Branch: "feature/x", Upstream: "origin/feature/x", Ahead: 3, Behind: 7, Stashes: 2,
		Staged: 2, Unstaged: 2, Conflicts: 1, Untracked: 1, IsDirty: true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestGitConflictIsNotClean(t *testing.T) {
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	testrepo.Git(t, dir)
	testrepo.Run(t, dir, "git", "switch", "-qc", "other")
	testrepo.Commit(t, dir, "file", "theirs\n", "theirs")
	testrepo.Run(t, dir, "git", "switch", "-q", "main")
	testrepo.Commit(t, dir, "file", "ours\n", "ours")
	if _, err := testrepo.Try(dir, "git", "merge", "other"); err == nil {
		t.Fatal("expected a merge conflict")
	}

	status := mustStatus(t, gitRepo(dir))
	if status.Conflicts != 1 || !status.IsDirty || status.Operation != "merge" {
		t.Fatalf("unexpected status: %+v", status)
	}
	if status.Severity() != model.SeverityConflict || status.IsClean() {
		t.Fatalf("severity = %v", status.Severity())
	}
}

func TestGitStatusErrorIsNotClean(t *testing.T) {
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	testrepo.Write(t, filepath.Join(dir, ".git", "config"), "")
	_, err := Status(gitRepo(dir))
	if err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("expected git's own message, got %v", err)
	}
}

func TestDetectWorktreeAndSubmodule(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	main, lib := filepath.Join(root, "main"), filepath.Join(root, "lib")
	testrepo.Git(t, main)
	testrepo.Git(t, lib)
	testrepo.Run(t, main, "git", "worktree", "add", "-q", "../linked")
	testrepo.Run(t, main, "git", "submodule", "--quiet", "add", lib, "sub")

	for _, tc := range []struct {
		dir  string
		want Info
	}{
		{main, Info{VCS: model.Git}},
		{filepath.Join(root, "linked"), Info{VCS: model.Git, Worktree: true}},
		{filepath.Join(main, "sub"), Info{VCS: model.Git, Submodule: true}},
	} {
		if got, ok := Detect(tc.dir); !ok || got != tc.want {
			t.Errorf("Detect(%s) = %+v, %v; want %+v", tc.dir, got, ok, tc.want)
		}
	}
	if _, ok := Detect(root); ok {
		t.Error("a plain directory must not be detected")
	}
	if a, b := storeDir(gitRepo(main)), storeDir(gitRepo(filepath.Join(root, "linked"))); a != b {
		t.Errorf("worktrees should share storage: %s != %s", a, b)
	}
}

func TestGitLogScopeAndAuthor(t *testing.T) {
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	testrepo.Git(t, dir)
	testrepo.Run(t, dir, "git", "switch", "-qc", "feature")
	testrepo.Write(t, filepath.Join(dir, "b"), "b")
	testrepo.Run(t, dir, "git", "add", ".")
	testrepo.Run(t, dir, "git", "commit", "-qm", "feature commit", "--author=Other <o@example.com>")
	testrepo.Run(t, dir, "git", "switch", "-q", "main")
	testrepo.Write(t, filepath.Join(dir, "file"), "stashed")
	testrepo.Run(t, dir, "git", "stash", "-q")

	checkLog(t, gitRepo(dir))
	if status := mustStatus(t, gitRepo(dir)); status.Stashes != 1 {
		t.Fatalf("stashes = %d", status.Stashes)
	}
}

// checkLog expects "first commit" on main by Test User and "feature commit"
// on another branch by Other.
func checkLog(t *testing.T, repo model.Repo) {
	t.Helper()
	log := func(opts LogOptions) string {
		t.Helper()
		opts.Since = "2 days ago"
		lines, err := Log(repo, opts)
		if err != nil {
			t.Fatalf("Log: %v", err)
		}
		return strings.Join(lines, "\n")
	}
	if got := log(LogOptions{}); !strings.HasSuffix(got, " Test User | first commit") || strings.Contains(got, "feature") {
		t.Errorf("current branch log: %q", got)
	}
	if got := log(LogOptions{AllBranches: true}); strings.Count(got, "\n") != 1 || !strings.Contains(got, "Other | feature commit") {
		t.Errorf("all branches log: %q", got)
	}
	if got := log(LogOptions{AllBranches: true, Author: "Other"}); strings.Contains(got, "first commit") || got == "" {
		t.Errorf("author log: %q", got)
	}
	authors, err := Authors(repo, LogOptions{Since: "2 days ago", AllBranches: true})
	if err != nil || len(authors) != 2 {
		t.Errorf("Authors = %v, %v", authors, err)
	}
}
