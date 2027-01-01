package fswatch

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/testrepo"
	"github.com/echaouchna/git-scope/internal/vcs"
)

func TestMain(m *testing.M) { testrepo.Main(m) }

// quiet is how long nothing must happen to conclude that nothing will.
const quiet = 600 * time.Millisecond

type result struct {
	paths []string
	err   error
}

// next returns the next report, or false if nothing happens for a while.
func next(rw *RepoWatcher, wait time.Duration) (result, bool) {
	ch := make(chan result, 1)
	go func() {
		paths, err := rw.Wait()
		ch <- result{paths, err}
	}()
	select {
	case r := <-ch:
		return r, true
	case <-time.After(wait):
		return result{}, false
	}
}

func expect(t *testing.T, rw *RepoWatcher, what, repo string) {
	t.Helper()
	r, ok := next(rw, 5*time.Second)
	if !ok || r.err != nil || !slices.Contains(r.paths, repo) {
		t.Fatalf("%s: got %+v (reported: %v), want %s", what, r, ok, repo)
	}
	settle(t, rw)
}

// settle drains follow-up events. It fails if they never stop.
func settle(t *testing.T, rw *RepoWatcher) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-rw.ready:
		case <-time.After(quiet):
			return
		case <-deadline:
			t.Fatal("events never stopped")
		}
	}
}

func start(t *testing.T, repos []model.Repo, opts Options) *RepoWatcher {
	t.Helper()
	rw, err := newRepoWatcher(repos, opts, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rw.Close() })
	settle(t, rw)
	return rw
}

func TestReportsOnlyTheChangedRepo(t *testing.T) {
	t.Parallel()
	root := testrepo.Dir(t)
	a, b := filepath.Join(root, "a"), filepath.Join(root, "a", "nested")
	testrepo.Git(t, a)
	testrepo.Git(t, b)
	testrepo.Write(t, filepath.Join(a, "skip", "x"), "")
	rw := start(t, []model.Repo{{Path: a, VCS: model.Git}, {Path: b, VCS: model.Git}},
		Options{Roots: []string{root}, Ignore: []string{"path:a/skip"}})

	testrepo.Write(t, filepath.Join(b, "file"), "changed")
	r, ok := next(rw, 5*time.Second)
	if !ok || !slices.Equal(r.paths, []string{b}) {
		t.Fatalf("got %+v, want only %s", r, b)
	}
	settle(t, rw)

	testrepo.Run(t, a, "git", "branch", "build/x")
	expect(t, rw, "new branch", a)

	testrepo.Write(t, filepath.Join(a, "skip", "x"), "changed")
	if r, ok := next(rw, quiet); ok {
		t.Fatalf("ignored path was reported: %+v", r)
	}
}

func TestFollowsRecreatedDirectories(t *testing.T) {
	t.Parallel()
	a := testrepo.Dir(t)
	testrepo.Git(t, a)
	rw := start(t, []model.Repo{{Path: a, VCS: model.Git}}, Options{})
	dir := filepath.Join(a, "dir")
	for range 2 {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		expect(t, rw, "mkdir", a)
		testrepo.Write(t, filepath.Join(dir, "f"), "x")
		expect(t, rw, "file in new directory", a)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		expect(t, rw, "rmdir", a)
	}
}

func TestReadingStatusDoesNotTriggerItself(t *testing.T) {
	t.Parallel()
	for _, kind := range []model.VCS{model.Git, model.JJ} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			root := testrepo.Dir(t)
			repo := model.Repo{Path: filepath.Join(root, "repo"), VCS: kind}
			if kind == model.JJ {
				testrepo.RequireJJ(t)
				testrepo.JJ(t, repo.Path, true)
			} else {
				testrepo.Git(t, repo.Path)
			}
			rw := start(t, []model.Repo{repo}, Options{Roots: []string{root}})
			testrepo.Write(t, filepath.Join(repo.Path, "file"), "changed")
			expect(t, rw, "edit", repo.Path)
			if s, err := vcs.Status(repo); err != nil || !s.IsDirty {
				t.Fatalf("status = %+v, %v", s, err)
			}
			if r, ok := next(rw, quiet); ok {
				t.Fatalf("reading the status caused an event: %+v", r)
			}
		})
	}
}

func TestClose(t *testing.T) {
	t.Parallel()
	dir := testrepo.Dir(t)
	testrepo.Git(t, dir)
	rw := start(t, []model.Repo{{Path: dir, VCS: model.Git}}, Options{})
	_ = rw.Close()
	_ = rw.Close()
	if r, ok := next(rw, time.Second); !ok || r.err != nil || r.paths != nil {
		t.Fatalf("Wait after Close = %+v, %v", r, ok)
	}
}

func TestFailedWatchesDoNotUseTheBudget(t *testing.T) {
	t.Parallel()
	rw, err := newRepoWatcher(nil, Options{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rw.Close() })
	if err := rw.addDir(filepath.Join(testrepo.Dir(t), "missing"), "repo", 0); err != nil {
		t.Fatal(err)
	}
	// Listable but gone by the time it is watched: stand in for the race.
	dir := testrepo.Dir(t)
	if err := rw.watcher.Close(); err != nil {
		t.Fatal(err)
	}
	if err := rw.addDir(dir, "repo", 0); err == nil {
		t.Fatal("watching with a closed watcher should fail")
	}
	if rw.used != 0 || len(rw.cost) != 0 || len(rw.owners) != 0 {
		t.Fatalf("used %d, cost %v, owners %v", rw.used, rw.cost, rw.owners)
	}
}

func TestOnlyReposOverTheBudgetNeedPolling(t *testing.T) {
	t.Parallel()
	root := testrepo.Dir(t)
	small, large := filepath.Join(root, "small"), filepath.Join(root, "large")
	testrepo.Git(t, small)
	testrepo.Git(t, large)
	for i := range 300 {
		testrepo.Write(t, filepath.Join(large, "many", strconv.Itoa(i)), "x")
	}
	rw, err := newRepoWatcher([]model.Repo{{Path: large, VCS: model.Git}, {Path: small, VCS: model.Git}}, Options{Roots: []string{root}}, 200)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rw.Close() })
	settle(t, rw)
	if got := rw.Unwatched(); !slices.Equal(got, []string{large}) {
		t.Fatalf("unwatched = %v", got)
	}
	testrepo.Write(t, filepath.Join(small, "file"), "changed")
	expect(t, rw, "edit in the small repo", small)
	testrepo.Run(t, large, "git", "branch", "topic")
	expect(t, rw, "new branch in the large repo", large)

	// A repository that grows too large while it is watched needs polling too.
	for i := range 300 {
		testrepo.Write(t, filepath.Join(root, "outside", strconv.Itoa(i)), "x")
	}
	if err := os.Rename(filepath.Join(root, "outside"), filepath.Join(small, "outside")); err != nil {
		t.Fatal(err)
	}
	expect(t, rw, "large directory moved in", small)
	if got := rw.Unwatched(); !slices.Equal(got, []string{large, small}) {
		t.Fatalf("unwatched = %v", got)
	}
}

func TestLockFilesInTheWorkingTreeAreReported(t *testing.T) {
	t.Parallel()
	a := testrepo.Dir(t)
	testrepo.Git(t, a)
	rw := start(t, []model.Repo{{Path: a, VCS: model.Git}}, Options{})
	for range 2 { // create, then edit
		testrepo.Write(t, filepath.Join(a, "Cargo.lock"), time.Now().String())
		expect(t, rw, "Cargo.lock", a)
	}
	testrepo.Write(t, filepath.Join(a, ".git", "refs", "heads", "x.lock"), "")
	if r, ok := next(rw, quiet); ok {
		t.Fatalf("git's lock file was reported: %+v", r)
	}
}

func BenchmarkNewRepoWatcher(b *testing.B) {
	root := b.TempDir()
	var repos []model.Repo
	for i := range 50 {
		repo := filepath.Join(root, strconv.Itoa(i))
		for _, dir := range []string{".git/refs/heads", "src/a", "src/b", "docs"} {
			if err := os.MkdirAll(filepath.Join(repo, dir), 0o755); err != nil {
				b.Fatal(err)
			}
		}
		repos = append(repos, model.Repo{Path: repo, VCS: model.Git})
	}
	for b.Loop() {
		rw, err := NewRepoWatcher(repos, Options{Roots: []string{root}})
		if err != nil {
			b.Fatal(err)
		}
		_ = rw.Close()
	}
}
