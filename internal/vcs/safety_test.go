package vcs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/testrepo"
)

func branchesOf(t *testing.T, dir string) string {
	t.Helper()
	return strings.Join(strings.Fields(testrepo.Run(t, dir, "git", "for-each-ref", "--format=%(refname:short)", "refs/heads")), " ")
}

// git looks for a repository in the parent directories, so commands in a broken
// one used to change the repository around it.
func TestBrokenRepoDoesNotAffectItsParent(t *testing.T) {
	testrepo.Setup(t)
	parent := testrepo.Dir(t)
	testrepo.Git(t, parent)
	child := filepath.Join(parent, "child")
	if err := os.MkdirAll(filepath.Join(child, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if s, err := Status(gitRepo(child)); err == nil {
		t.Errorf("status of the parent was reported: %+v", s)
	}
	repos := []model.Repo{gitRepo(child)}
	if e := batch(t, context.Background(), repos, CreateBranch, "oops")[child]; e.Err == nil {
		t.Error("the action should fail")
	}
	if steps := Plan(repos, BatchOptions{Action: CreateBranch, Branch: "oops"}); steps[0].Skip == "" {
		t.Error("the plan should skip it")
	}
	// The same without the environment variable, as in paths that have a colon.
	t.Setenv("GIT_CEILING_DIRECTORIES", "")
	if prefix := testrepo.Run(t, child, "git", "rev-parse", "--show-prefix"); strings.TrimSpace(prefix) != "child/" {
		t.Errorf("checkIdentity relies on the prefix, got %q", prefix)
	}
	if got := branchesOf(t, parent); got != "main" {
		t.Errorf("the parent has branches %s", got)
	}
}

func TestInheritedGitDirIsIgnored(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	testrepo.Git(t, a)
	testrepo.Git(t, b)
	t.Setenv("GIT_DIR", filepath.Join(a, ".git"))
	e := batch(t, context.Background(), []model.Repo{gitRepo(b)}, CreateBranch, "topic")[b]
	if e.Err != nil {
		t.Fatal(e.Err, e.Output)
	}
	if err := os.Unsetenv("GIT_DIR"); err != nil {
		t.Fatal(err)
	}
	if got := branchesOf(t, a) + " / " + branchesOf(t, b); got != "main / main topic" {
		t.Fatalf("branches = %s", got)
	}
}

func TestPlan(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	main, linked := filepath.Join(root, "main"), filepath.Join(root, "linked")
	testrepo.Git(t, main)
	testrepo.Run(t, main, "git", "branch", "topic")
	testrepo.Run(t, main, "git", "worktree", "add", "-q", linked, "-b", "side")
	plan := func(action Action, branch string, dirs ...string) string {
		t.Helper()
		var repos []model.Repo
		for _, dir := range dirs {
			repos = append(repos, gitRepo(dir))
		}
		var got []string
		for _, step := range Plan(repos, BatchOptions{Action: action, Branch: branch}) {
			got = append(got, step.Skip)
		}
		return strings.Join(got, "|")
	}
	shares := "it shares its branches with " + main + ", which gets "
	for _, tc := range []struct{ got, want string }{
		{plan(CreateBranch, "new", main, linked), "|" + shares + "new"},
		{plan(CreateBranch, "topic", main), "it already has a branch topic"},
		{plan(Switch, "topic", main, linked), "|" + shares + "topic"},
		{plan(Switch, "missing", main), "it has no branch missing"},
		{plan(Switch, "main", main), ""},
		{plan(Merge, "topic", main, linked), "|"},
		{plan(Merge, "missing", main), "it has no branch missing"},
		{plan(PullRebase, "", main), "main has no upstream to pull from"},
		{plan(Push, "", main), ""},
		{plan(Fetch, "", main), ""},
	} {
		if tc.got != tc.want {
			t.Errorf("got  %q\nwant %q", tc.got, tc.want)
		}
	}
	if got := plan(Switch, "side", main); !strings.HasPrefix(got, "side is checked out in ") {
		t.Errorf("branch of another worktree: %q", got)
	}
	testrepo.Write(t, filepath.Join(main, ".git", "MERGE_HEAD"), "x")
	if got := plan(Switch, "topic", main); got != "a merge is in progress" {
		t.Errorf("during a merge: %q", got)
	}
	// What a plan lets through works.
	if err := os.Remove(filepath.Join(main, ".git", "MERGE_HEAD")); err != nil {
		t.Fatal(err)
	}
	repos := Runnable(Plan([]model.Repo{gitRepo(main), gitRepo(linked)}, BatchOptions{Action: CreateBranch, Branch: "new"}))
	if e := batch(t, context.Background(), repos, CreateBranch, "new"); len(e) != 1 || e[main].Err != nil {
		t.Errorf("events = %+v", e)
	}
}

func TestPlanJJBookmarks(t *testing.T) {
	testrepo.RequireJJ(t)
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	testrepo.JJ(t, a, true)
	testrepo.Run(t, a, "jj", "workspace", "add", b)
	repos := []model.Repo{jjRepo(a), jjRepo(b)}
	if steps := Plan(repos, BatchOptions{Action: CreateBranch, Branch: "new"}); steps[0].Skip != "" || !strings.Contains(steps[1].Skip, "shares") {
		t.Errorf("new: %+v", steps)
	}
	if steps := Plan(repos, BatchOptions{Action: CreateBranch, Branch: "main"}); len(Runnable(steps)) != 0 {
		t.Errorf("main: %+v", steps)
	}
}

func TestUnpushedWork(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "seed"))
	testrepo.Run(t, root, "git", "clone", "-q", "--bare", "seed", "remote.git")
	testrepo.Run(t, root, "git", "clone", "-q", "remote.git", "repo")
	dir := filepath.Join(root, "repo")
	run := func(args ...string) { t.Helper(); testrepo.Run(t, dir, append([]string{"git"}, args...)...) }
	check := func(what string, ahead int, others, stale string) {
		t.Helper()
		s := mustStatus(t, gitRepo(dir))
		if s.Ahead != ahead || strings.Join(s.UnpushedBranches, " ") != others || strings.Join(s.StaleBranches, " ") != stale {
			t.Errorf("%s: ahead %d, others %v, stale %v", what, s.Ahead, s.UnpushedBranches, s.StaleBranches)
		}
		if want := ahead > 0 || others != ""; s.NeedsAttention() != want {
			t.Errorf("%s: needs attention = %v", what, !want)
		}
	}
	check("fresh clone", 0, "", "")
	if s := mustStatus(t, gitRepo(dir)); !s.LastFetch.IsZero() {
		t.Errorf("last fetch = %v", s.LastFetch)
	}
	run("switch", "-qc", "feature")
	check("new branch", 0, "", "")
	testrepo.Commit(t, dir, "f", "x", "local work")
	testrepo.Commit(t, dir, "f", "y", "more local work")
	check("no upstream", 2, "", "")
	run("switch", "-q", "main")
	check("on another branch", 0, "feature", "")
	run("pack-refs", "--all")
	check("packed refs", 0, "feature", "")
	run("push", "-q", "-u", "origin", "feature")
	check("pushed", 0, "", "")
	run("branch", "old")
	testrepo.Run(t, dir, "git", "commit", "-q", "--allow-empty", "-m", "ahead")
	check("ahead of the upstream", 1, "", "")
	run("push", "-q")
	check("a branch behind its remote", 0, "", "")

	// Answers saved by an earlier run are used only while nothing changed.
	run("switch", "-qc", "saved")
	testrepo.Run(t, dir, "git", "commit", "-q", "--allow-empty", "-m", "saved")
	check("before saving", 1, "", "")
	SaveUnpushed()
	unpushedCache.Clear()
	LoadUnpushed()
	if _, ok := unpushedCache.Load(dir); !ok {
		t.Error("the answer was not saved")
	}
	check("loaded", 1, "", "")
	testrepo.Run(t, dir, "git", "commit", "-q", "--allow-empty", "-m", "saved too")
	check("outdated", 2, "", "")
	run("switch", "-q", "main")
	run("branch", "-qD", "saved")

	// Someone merged the branch by squashing it, and deleted it.
	run("push", "-q", "origin", "--delete", "feature")
	run("fetch", "-q", "--prune")
	check("deleted upstream", 0, "", "feature")
	if s := mustStatus(t, gitRepo(dir)); s.LastFetch.IsZero() {
		t.Error("last fetch is unknown")
	}
	run("switch", "-q", "feature")
	check("deleted upstream, checked out", 2, "", "")
	if s := mustStatus(t, gitRepo(dir)); !s.UpstreamGone {
		t.Error("the upstream should be reported as gone")
	}
	run("switch", "-q", "--detach", "main")
	testrepo.Commit(t, dir, "g", "x", "detached work")
	check("detached", 1, "", "feature")

	// Two branches at the same commit, one of them with a deleted upstream.
	run("switch", "-q", "main")
	run("branch", "--no-track", "twin", "feature")
	run("branch", "--no-track", "triplet", "feature")
	check("branches at the same commit", 0, "triplet twin", "feature")

	// Without a remote, there is nowhere to push to.
	local := filepath.Join(root, "seed")
	testrepo.Commit(t, local, "f", "x", "work")
	if s := mustStatus(t, gitRepo(local)); s.NeedsAttention() {
		t.Errorf("no remote: %+v", s)
	}
}

func TestUnpushedWorkWithReftable(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "seed"))
	if out, err := testrepo.Try(root, "git", "clone", "-q", "--ref-format=reftable", "seed", "repo"); err != nil {
		t.Skip("this git has no reftable support:", out)
	}
	dir := filepath.Join(root, "repo")
	for _, want := range []int{0, 1, 2} {
		if s := mustStatus(t, gitRepo(dir)); s.Ahead != want {
			t.Fatalf("ahead = %d, want %d", s.Ahead, want)
		}
		if want == 0 {
			testrepo.Run(t, dir, "git", "switch", "-qc", "feature")
		}
		testrepo.Run(t, dir, "git", "commit", "-q", "--allow-empty", "-m", "work")
	}
}

func TestJJUnpushedBookmarks(t *testing.T) {
	testrepo.RequireJJ(t)
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "seed"))
	testrepo.Run(t, root, "git", "clone", "-q", "--bare", "seed", "remote.git")
	testrepo.Run(t, root, "jj", "git", "clone", "remote.git", "repo")
	dir := filepath.Join(root, "repo")
	testrepo.Write(t, filepath.Join(dir, "f"), "x")
	testrepo.Run(t, dir, "jj", "commit", "-m", "work")
	testrepo.Run(t, dir, "jj", "bookmark", "create", "feature", "-r", "@-")
	testrepo.Run(t, dir, "jj", "new", "main")
	if s := mustStatus(t, jjRepo(dir)); !slices.Equal(s.UnpushedBranches, []string{"feature"}) || s.Ahead != 0 {
		t.Fatalf("status = %+v", s)
	}
	testrepo.Run(t, dir, "jj", "new", "feature")
	if s := mustStatus(t, jjRepo(dir)); len(s.UnpushedBranches) != 0 || s.Ahead != 1 {
		t.Fatalf("on the bookmark: %+v", s)
	}
	details, err := ReadDetails(jjRepo(dir))
	if err != nil || len(details.Commits) != 2 || details.Commits[0].Subject != "work" {
		t.Fatalf("details = %+v, %v", details, err)
	}
}

// Standups are about the user's own branches, not about what others pushed.
func TestLogLeavesOutRemoteOnlyCommits(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	seed := filepath.Join(root, "seed")
	testrepo.Git(t, seed)
	testrepo.Run(t, seed, "git", "switch", "-qc", "theirs")
	testrepo.Commit(t, seed, "t", "x", "their commit")
	testrepo.Run(t, seed, "git", "switch", "-q", "main")
	repos := []model.Repo{gitRepo(filepath.Join(root, "git"))}
	testrepo.Run(t, root, "git", "clone", "-q", "seed", "git")
	if hasBinary("jj") {
		testrepo.Run(t, root, "jj", "git", "clone", "seed", "jj")
		repos = append(repos, jjRepo(filepath.Join(root, "jj")))
	}
	for _, repo := range repos {
		lines, err := Log(repo, LogOptions{Since: "2 days ago", AllBranches: true})
		if got := strings.Join(lines, "\n"); err != nil || !strings.Contains(got, "first commit") || strings.Contains(got, "their commit") {
			t.Errorf("%s: %v\n%s", repo.VCS, err, got)
		}
	}
	dir := repos[0].Path
	testrepo.Run(t, dir, "git", "switch", "-q", "--detach")
	testrepo.Commit(t, dir, "d", "x", "detached commit")
	repo := gitRepo(dir)
	repo.Status = mustStatus(t, repo)
	if lines, err := Log(repo, LogOptions{Since: "2 days ago", AllBranches: true}); err != nil || !strings.Contains(strings.Join(lines, "\n"), "detached commit") {
		t.Errorf("detached: %v %v", lines, err)
	}
}

func TestNothingPushedYet(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Run(t, root, "git", "init", "-q", "--bare", "remote.git")
	repos := []model.Repo{gitRepo(filepath.Join(root, "git"))}
	testrepo.Git(t, repos[0].Path)
	if hasBinary("jj") {
		repos = append(repos, jjRepo(filepath.Join(root, "jj")))
		testrepo.JJ(t, repos[1].Path, false)
	}
	for _, repo := range repos {
		if s := mustStatus(t, repo); s.NeedsAttention() {
			t.Errorf("%s without a remote: %+v", repo.VCS, s)
		}
		argv := []string{"git", "remote", "add", "origin", filepath.Join(root, "remote.git")}
		if repo.VCS == model.JJ {
			argv = append([]string{"jj"}, argv...)
		}
		testrepo.Run(t, repo.Path, argv...)
		if s := mustStatus(t, repo); s.Ahead != 1 {
			t.Errorf("%s with an empty remote: %+v", repo.VCS, s)
		}
	}
	// A deleted upstream that was a local branch says nothing about remotes.
	dir := filepath.Join(root, "local")
	testrepo.Git(t, dir)
	testrepo.Run(t, dir, "git", "switch", "-qc", "topic", "--track", "main")
	testrepo.Run(t, dir, "git", "branch", "-qD", "main")
	if s := mustStatus(t, gitRepo(dir)); s.Ahead != 0 || !s.UpstreamGone {
		t.Errorf("deleted local upstream: %+v", s)
	}
}

// The user confirms a merge into one branch; it must not go into another.
func TestActionsStopIfTheRepoMovedOn(t *testing.T) {
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	testrepo.Git(t, dir)
	testrepo.Run(t, dir, "git", "switch", "-qc", "topic")
	testrepo.Commit(t, dir, "t", "x", "topic")
	testrepo.Run(t, dir, "git", "switch", "-q", "main")
	testrepo.Run(t, dir, "git", "branch", "other")
	plan := func() []model.Repo {
		return Runnable(Plan([]model.Repo{gitRepo(dir)}, BatchOptions{Action: Merge, Branch: "topic"}))
	}
	merge := func(repos []model.Repo) error {
		return batch(t, context.Background(), repos, Merge, "topic")[dir].Err
	}
	for what, change := range map[string][]string{
		"for main, but other": {"switch", "-q", "other"},
		"for main, but (det":  {"switch", "-q", "--detach"},
		"has other commits":   {"commit", "-q", "--allow-empty", "-m", "more"},
	} {
		repos := plan()
		testrepo.Run(t, dir, append([]string{"git"}, change...)...)
		if err := merge(repos); err == nil || !strings.Contains(err.Error(), what) {
			t.Errorf("%v: got %v, want %q", change, err, what)
		}
		testrepo.Run(t, dir, "git", "switch", "-q", "main")
	}
	if err := merge(plan()); err != nil {
		t.Errorf("unchanged: %v", err)
	}
}

func TestJJActionsStopIfTheRepoMovedOn(t *testing.T) {
	testrepo.RequireJJ(t)
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	testrepo.JJ(t, dir, true)
	plan := func() []model.Repo {
		return Runnable(Plan([]model.Repo{jjRepo(dir)}, BatchOptions{Action: Switch, Branch: "main"}))
	}
	repos := plan()
	testrepo.Run(t, dir, "jj", "new", "main")
	if e := batch(t, context.Background(), repos, Switch, "main")[dir]; e.Err == nil {
		t.Error("another change was checked out")
	}
	if e := batch(t, context.Background(), plan(), Switch, "main")[dir]; e.Err != nil {
		t.Error(e.Err, e.Output)
	}
}

func TestSwitchNeedsTheExactRemoteBranch(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	seed, dir := filepath.Join(root, "seed"), filepath.Join(root, "repo")
	testrepo.Git(t, seed)
	testrepo.Run(t, seed, "git", "branch", "feat/deep")
	testrepo.Run(t, root, "git", "clone", "-q", "--origin", "my/remote", "seed", "repo")
	for branch, want := range map[string]string{"deep": "it has no branch deep", "feat/deep": ""} {
		if got := Plan([]model.Repo{gitRepo(dir)}, BatchOptions{Action: Switch, Branch: branch})[0].Skip; got != want {
			t.Errorf("%s: %q", branch, got)
		}
	}
}

func TestPushSaysWhatItLeavesOut(t *testing.T) {
	repo := gitRepo(testrepo.Dir(t))
	testrepo.Setup(t)
	testrepo.Git(t, repo.Path)
	repo.Status = model.RepoStatus{Branch: "main", Upstream: "origin/main", UnpushedBranches: []string{"forgotten"}}
	step := Plan([]model.Repo{repo}, BatchOptions{Action: Push})[0]
	if len(step.Notes) != 1 || !strings.Contains(step.Notes[0], "forgotten") {
		t.Fatalf("notes = %v", step.Notes)
	}
}
