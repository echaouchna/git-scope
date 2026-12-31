package vcs

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/testrepo"
)

func jjRepo(dir string) model.Repo { return model.Repo{Name: "r", Path: dir, VCS: model.JJ} }

func TestJJStatus(t *testing.T) {
	testrepo.RequireJJ(t)
	for name, colocate := range map[string]bool{"colocated": true, "separate": false} {
		t.Run(name, func(t *testing.T) {
			testrepo.Setup(t)
			root := testrepo.Dir(t)
			dir := filepath.Join(root, "repo")
			testrepo.JJ(t, dir, colocate)
			repo := jjRepo(dir)

			if info, ok := Detect(dir); !ok || info != (Info{VCS: model.JJ}) {
				t.Fatalf("Detect = %+v, %v", info, ok)
			}
			clean := mustStatus(t, repo)
			if clean.Branch != "main" || clean.ChangeID == "" || clean.Severity() != model.SeverityClean {
				t.Fatalf("clean status: %+v", clean)
			}
			if time.Since(clean.LastCommit) > time.Hour {
				t.Fatalf("last commit = %v", clean.LastCommit)
			}

			testrepo.Run(t, root, "git", "init", "-q", "--bare", "remote.git")
			testrepo.Run(t, dir, "jj", "git", "remote", "add", "origin", filepath.Join(root, "remote.git"))
			testrepo.Run(t, dir, "jj", "bookmark", "track", "main", "--remote=origin")
			testrepo.Run(t, dir, "jj", "git", "push")
			testrepo.Write(t, filepath.Join(dir, "second"), "2\n")
			testrepo.Run(t, dir, "jj", "commit", "-m", "second")
			if s := mustStatus(t, repo); s.Ahead != 1 || s.Behind != 0 || s.IsDirty {
				t.Fatalf("one unpushed commit: %+v", s)
			}

			// Another clone moves main forward on the remote.
			testrepo.Run(t, root, "git", "clone", "-q", "remote.git", "other", "--branch", "main")
			testrepo.Commit(t, filepath.Join(root, "other"), "theirs", "x\n", "theirs")
			testrepo.Run(t, filepath.Join(root, "other"), "git", "push", "-q")
			testrepo.Run(t, dir, "jj", "git", "fetch")
			testrepo.Write(t, filepath.Join(dir, "file"), "changed\n")
			testrepo.Write(t, filepath.Join(dir, "new"), "new\n")
			s := mustStatus(t, repo)
			if s.Ahead != 2 || s.Unstaged != 2 || !s.IsDirty {
				t.Fatalf("unpushed and dirty: %+v", s)
			}
		})
	}
}

func TestJJStatusLeavesNoTrace(t *testing.T) {
	testrepo.RequireJJ(t)
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	testrepo.JJ(t, dir, true)
	testrepo.Write(t, filepath.Join(dir, "new"), "new\n")

	ops := func() string {
		return testrepo.Run(t, dir, "jj", "op", "log", "--no-graph", "--ignore-working-copy", "-T", `id ++ "\n"`)
	}
	before := ops()
	if s := mustStatus(t, jjRepo(dir)); s.Unstaged != 1 {
		t.Fatalf("new file not seen: %+v", s)
	}
	if after := ops(); after != before {
		t.Fatalf("status changed the operation log:\n%s\nvs\n%s", before, after)
	}
}

func TestJJConflictAndWorkspace(t *testing.T) {
	testrepo.RequireJJ(t)
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	dir := filepath.Join(root, "repo")
	testrepo.JJ(t, dir, false)
	for _, side := range []string{"left", "right"} {
		testrepo.Run(t, dir, "jj", "new", "main", "-m", side)
		testrepo.Write(t, filepath.Join(dir, "file"), side+"\n")
		testrepo.Run(t, dir, "jj", "bookmark", "create", side, "-r", "@")
	}
	testrepo.Run(t, dir, "jj", "new", "left", "right")
	if s := mustStatus(t, jjRepo(dir)); s.Conflicts != 1 || s.Severity() != model.SeverityConflict {
		t.Fatalf("conflict: %+v", s)
	}

	names, err := Branches(jjRepo(dir))
	slices.Sort(names)
	if err != nil || !slices.Equal(names, []string{"left", "main", "right"}) {
		t.Fatalf("Branches = %v, %v", names, err)
	}

	testrepo.Run(t, dir, "jj", "workspace", "add", "../second")
	second := filepath.Join(root, "second")
	if info, ok := Detect(second); !ok || !info.Worktree || info.VCS != model.JJ {
		t.Fatalf("Detect(workspace) = %+v, %v", info, ok)
	}
	if storeDir(jjRepo(dir)) != storeDir(jjRepo(second)) {
		t.Fatal("workspaces should share storage")
	}
	mustStatus(t, jjRepo(second))
}

func TestJJLogScopeAndAuthor(t *testing.T) {
	testrepo.RequireJJ(t)
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	testrepo.JJ(t, dir, true)
	testrepo.Write(t, filepath.Join(dir, "b"), "b")
	testrepo.Run(t, dir, "jj", "--config=user.name=Other", "commit", "-m", "feature commit")
	testrepo.Run(t, dir, "jj", "metaedit", "-r", "@-", "--author", "Other <o@example.com>")
	testrepo.Run(t, dir, "jj", "bookmark", "create", "feature", "-r", "@-")
	testrepo.Run(t, dir, "jj", "new", "main")
	checkLog(t, jjRepo(dir))
}

func TestDetectColocatedFallsBackToGit(t *testing.T) {
	dir := testrepo.Dir(t)
	for _, d := range []string{".git", ".jj/repo"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", "")
	if info, ok := Detect(dir); !ok || info.VCS != model.Git {
		t.Fatalf("Detect without jj installed = %+v, %v", info, ok)
	}
}
