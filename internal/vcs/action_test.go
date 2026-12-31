package vcs

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/testrepo"
)

func TestCommandsValidatesBranch(t *testing.T) {
	t.Parallel()
	for _, branch := range []string{"", "  ", "--force"} {
		for _, kind := range []model.VCS{model.Git, model.JJ} {
			if _, err := Commands(kind, Switch, branch); err == nil {
				t.Errorf("Commands(%s, switch, %q) should fail", kind, branch)
			}
		}
	}
	for _, action := range []Action{Fetch, PullRebase, Push, Switch, CreateBranch, Merge} {
		for _, kind := range []model.VCS{model.Git, model.JJ} {
			if cmds, err := Commands(kind, action, "main"); err != nil || len(cmds) == 0 {
				t.Errorf("Commands(%s, %s) = %v, %v", kind, action, cmds, err)
			}
		}
	}
	if _, err := Commands(model.Git, "bogus", ""); err == nil {
		t.Error("unknown actions should fail")
	}
}

func batch(t *testing.T, ctx context.Context, repos []model.Repo, action Action, branch string) map[string]Event {
	t.Helper()
	var mu sync.Mutex
	done := map[string]Event{}
	RunBatch(ctx, repos, BatchOptions{Action: action, Branch: branch}, func(e Event) {
		mu.Lock()
		defer mu.Unlock()
		if e.Done {
			done[e.Repo.Path] = e
		}
	})
	return done
}

func TestRunBatchOnGitAndJJ(t *testing.T) {
	testrepo.RequireJJ(t)
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	git, jj := filepath.Join(root, "git"), filepath.Join(root, "jj")
	testrepo.Git(t, git)
	testrepo.JJ(t, jj, true)
	repos := []model.Repo{gitRepo(git), jjRepo(jj)}
	run := func(action Action, branch string) {
		t.Helper()
		done := batch(t, context.Background(), repos, action, branch)
		if len(done) != 2 {
			t.Fatalf("%s: %d results", action, len(done))
		}
		for path, e := range done {
			if e.Err != nil {
				t.Fatalf("%s in %s: %v\n%s", action, path, e.Err, e.Output)
			}
		}
	}

	run(CreateBranch, "feat/x")
	testrepo.Commit(t, git, "feature", "x\n", "feature work")
	testrepo.Write(t, filepath.Join(jj, "feature"), "x\n")
	testrepo.Run(t, jj, "jj", "describe", "-m", "feature work")
	run(Switch, "main")
	for _, repo := range repos {
		if s := mustStatus(t, repo); s.Branch != "main" || s.IsDirty {
			t.Fatalf("after switch: %+v", s)
		}
	}
	testrepo.Commit(t, git, "main-work", "y\n", "main work")
	testrepo.Write(t, filepath.Join(jj, "main-work"), "y\n")
	testrepo.Run(t, jj, "jj", "commit", "-m", "main work")
	run(Merge, "feat/x")
	if out := testrepo.Run(t, git, "git", "log", "-1", "--format=%P"); len(strings.Fields(out)) != 2 {
		t.Fatalf("git merge parents: %q", out)
	}
	if out := testrepo.Run(t, jj, "jj", "log", "--no-graph", "-r", "@-", "-T", `description.first_line() ++ "\n"`); !strings.Contains(out, "main work") || !strings.Contains(out, "feature work") {
		t.Fatalf("jj merge parents: %q", out)
	}
}

func TestRemoteActionsOnGitAndJJ(t *testing.T) {
	testrepo.RequireJJ(t)
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	seed := filepath.Join(root, "seed")
	testrepo.Git(t, seed)
	testrepo.Run(t, root, "git", "clone", "-q", "--bare", "seed", "remote.git")
	testrepo.Run(t, root, "git", "clone", "-q", "remote.git", "git")
	testrepo.Run(t, root, "jj", "git", "clone", "remote.git", "jj")
	git, jj := gitRepo(filepath.Join(root, "git")), jjRepo(filepath.Join(root, "jj"))
	repos := []model.Repo{git, jj}

	testrepo.Run(t, seed, "git", "remote", "add", "origin", "../remote.git")
	testrepo.Commit(t, seed, "theirs", "x\n", "theirs")
	testrepo.Run(t, seed, "git", "push", "-q", "origin", "main")
	testrepo.Commit(t, git.Path, "ours", "y\n", "ours")
	testrepo.Write(t, filepath.Join(jj.Path, "ours-jj"), "y\n")
	testrepo.Run(t, jj.Path, "jj", "commit", "-m", "ours jj")

	run := func(repos []model.Repo, action Action) {
		t.Helper()
		for path, e := range batch(t, context.Background(), repos, action, "") {
			if e.Err != nil {
				t.Fatalf("%s in %s: %v\n%s", action, path, e.Err, e.Output)
			}
		}
	}
	run(repos, Fetch)
	if s := mustStatus(t, git); s.Ahead != 1 || s.Behind != 1 {
		t.Fatalf("git after fetch: %+v", s)
	}
	if s := mustStatus(t, jj); s.Ahead != 1 || s.Behind != 1 {
		t.Fatalf("jj after fetch: %+v", s)
	}
	run(repos, PullRebase)
	for _, repo := range repos {
		if s := mustStatus(t, repo); s.Ahead != 1 || s.Behind != 0 {
			t.Fatalf("%s after pull: %+v", repo.VCS, s)
		}
	}
	run([]model.Repo{git}, Push)
	run([]model.Repo{jj}, PullRebase)
	testrepo.Run(t, jj.Path, "jj", "bookmark", "set", "main", "-r", "@-")
	run([]model.Repo{jj}, Push)
	for _, repo := range repos {
		if s := mustStatus(t, repo); s.Ahead != 0 {
			t.Fatalf("%s after push: %+v", repo.VCS, s)
		}
	}
}

func TestRunBatchReportsFailuresAndCancellation(t *testing.T) {
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	testrepo.Git(t, dir)
	e := batch(t, context.Background(), []model.Repo{gitRepo(dir)}, Switch, "missing")[dir]
	if e.Err == nil || !strings.Contains(e.Output, "missing") {
		t.Fatalf("expected failure with output, got %+v", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if done := batch(t, ctx, []model.Repo{gitRepo(dir)}, Fetch, ""); len(done) != 0 {
		t.Fatalf("cancelled batch still ran: %v", done)
	}
}

func TestWorkerCountBounds(t *testing.T) {
	t.Parallel()
	for repos, want := range map[int]int{0: 0, 1: 1, 3: 3} {
		if got := WorkerCount(repos); got != want {
			t.Errorf("WorkerCount(%d) = %d, want %d", repos, got, want)
		}
	}
	if got := WorkerCount(1000); got < 4 || got > 16 {
		t.Errorf("WorkerCount(1000) = %d", got)
	}
}

func TestActionCommandIsNonInteractive(t *testing.T) {
	t.Parallel()
	cmd := actionCommand(context.Background(), ".", []string{"git", "fetch"}, false)
	env := strings.Join(cmd.Env, "\n")
	if !strings.Contains(env, "GIT_TERMINAL_PROMPT=0") || cmd.Stdin != nil {
		t.Fatal("batch commands must not prompt")
	}
	if Fetch.Timeout() != 60*time.Second || Switch.Timeout() != 45*time.Second {
		t.Fatal("unexpected timeouts")
	}
}

func TestFormatCommand(t *testing.T) {
	t.Parallel()
	if got := FormatCommand([]string{"jj", "new", "trunk()", "it's"}); got != `jj new 'trunk()' 'it'\''s'` {
		t.Fatalf("got %s", got)
	}
}
