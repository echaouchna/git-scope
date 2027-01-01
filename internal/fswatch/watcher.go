// Package fswatch reports which repositories changed on disk.
package fswatch

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/echaouchna/git-scope/internal/dirwalk"
	"github.com/echaouchna/git-scope/internal/ignore"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/vcs"
	"github.com/fsnotify/fsnotify"
)

// debounce groups bursts of events, such as a checkout, into one report.
const debounce = 50 * time.Millisecond

// kqueueBudget limits open files on macOS and the BSDs, where watching a
// directory keeps every file in it open.
const kqueueBudget = 8192

// ErrTooManyFiles means the repositories are too large to watch.
var ErrTooManyFiles = errors.New("too many files to watch")

// Options configures a watcher.
type Options struct {
	// Roots are the scanned roots, which "path:" ignore rules are relative to.
	Roots  []string
	Ignore []string
}

// RepoWatcher watches working trees and repository metadata.
type RepoWatcher struct {
	watcher *fsnotify.Watcher
	matcher *ignore.Matcher
	roots   []string
	budget  int

	ready  chan struct{}
	errors chan error
	done   chan struct{}
	close  sync.Once

	mu      sync.Mutex
	owners  map[string][]string // watched directory -> repositories it affects
	cost    map[string]int      // watched directory -> files it keeps open
	used    int                 // sum of cost
	changed map[string]bool
	repos   map[string]bool // paths of all repositories
	partly  map[string]bool // repositories with directories that are not watched
	meta    []string        // directories that git and jj keep their files in
}

// NewRepoWatcher starts watching the given repositories.
func NewRepoWatcher(repos []model.Repo, opts Options) (*RepoWatcher, error) {
	budget := 0
	switch runtime.GOOS {
	case "darwin", "freebsd", "openbsd", "netbsd", "dragonfly":
		budget = kqueueBudget
	}
	return newRepoWatcher(repos, opts, budget)
}

func newRepoWatcher(repos []model.Repo, opts Options, budget int) (*RepoWatcher, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	rw := &RepoWatcher{
		watcher: w,
		matcher: ignore.New(opts.Ignore...),
		roots:   opts.Roots,
		budget:  budget,
		ready:   make(chan struct{}, 1),
		errors:  make(chan error, 1),
		done:    make(chan struct{}),
		owners:  map[string][]string{},
		cost:    map[string]int{},
		changed: map[string]bool{},
		repos:   map[string]bool{},
		partly:  map[string]bool{},
	}
	for _, repo := range repos {
		rw.repos[repo.Path] = true
	}

	if err := rw.addAll(repos); err != nil {
		_ = rw.Close()
		return nil, err
	}
	go rw.loop()
	return rw, nil
}

// Close stops the watcher and releases resources.
func (rw *RepoWatcher) Close() error {
	var err error
	rw.close.Do(func() {
		close(rw.done)
		err = rw.watcher.Close()
	})
	return err
}

// Wait blocks until something changes and returns the paths of the affected
// repositories. It returns nil, nil once the watcher is closed.
func (rw *RepoWatcher) Wait() ([]string, error) {
	select {
	case <-rw.done:
		return nil, nil
	case err := <-rw.errors:
		return nil, err
	case <-rw.ready:
	}
	rw.mu.Lock()
	defer rw.mu.Unlock()
	paths := make([]string, 0, len(rw.changed))
	for path := range rw.changed {
		paths = append(paths, path)
	}
	clear(rw.changed)
	sort.Strings(paths)
	return paths, nil
}

func (rw *RepoWatcher) loop() {
	var timer <-chan time.Time
	for {
		select {
		case event, ok := <-rw.watcher.Events:
			if !ok {
				return
			}
			if rw.handle(event) && timer == nil {
				timer = time.After(debounce)
			}
		case <-timer:
			timer = nil
			select {
			case rw.ready <- struct{}{}:
			default:
			}
		case err, ok := <-rw.watcher.Errors:
			if !ok {
				return
			}
			rw.fail(err)
		case <-rw.done:
			return
		}
	}
}

func (rw *RepoWatcher) fail(err error) {
	select {
	case rw.errors <- err:
	default:
	}
}

// canAffectStatus filters out events that never change a status.
func (rw *RepoWatcher) canAffectStatus(event fsnotify.Event) bool {
	const relevant = fsnotify.Write | fsnotify.Create | fsnotify.Remove | fsnotify.Rename
	if event.Op&relevant == 0 {
		return false
	}
	if name := filepath.Base(event.Name); name == ".git" || name == ".jj" {
		return false
	}
	// git's lock files come and go with every command; the real change follows.
	// In a working tree, files such as Cargo.lock are like any other.
	if strings.HasSuffix(event.Name, ".lock") && rw.isMetadata(event.Name) {
		return false
	}
	// Windows also reports the directory that something changed in. It has its
	// own watch, unless it is ignored.
	if event.Op&relevant == fsnotify.Write {
		if info, err := os.Lstat(event.Name); err == nil && info.IsDir() {
			return false
		}
	}
	return true
}

func (rw *RepoWatcher) isMetadata(path string) bool {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	return slices.ContainsFunc(rw.meta, func(dir string) bool {
		return strings.HasPrefix(path, dir+string(filepath.Separator))
	})
}

// addMeta remembers directories that belong to git or jj.
func (rw *RepoWatcher) addMeta(dirs ...string) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	for _, dir := range dirs {
		if !slices.Contains(rw.meta, dir) {
			rw.meta = append(rw.meta, dir)
		}
	}
}

// handle records an event and reports whether it can affect a status.
func (rw *RepoWatcher) handle(event fsnotify.Event) bool {
	if !rw.canAffectStatus(event) {
		return false
	}

	rw.mu.Lock()
	owners := rw.owners[filepath.Dir(event.Name)]
	if len(owners) == 0 {
		owners = rw.owners[event.Name]
	}
	for _, owner := range owners {
		rw.changed[owner] = true
	}
	if event.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
		rw.forgetLocked(event.Name)
	}
	rw.mu.Unlock()

	// Follow new directories so files created inside them are noticed too.
	if event.Op&fsnotify.Create != 0 && len(owners) > 0 {
		if info, err := os.Lstat(event.Name); err == nil && info.IsDir() {
			for _, owner := range owners {
				if err := rw.tolerate(owner, rw.addTree(rw.list(event.Name, owner))); err != nil {
					rw.fail(err)
				}
			}
		}
	}
	return len(owners) > 0
}

// forgetLocked drops a removed directory tree, so that it is watched again if
// it comes back.
func (rw *RepoWatcher) forgetLocked(dir string) {
	if _, ok := rw.owners[dir]; !ok {
		return
	}
	for path := range rw.owners {
		if path == dir || strings.HasPrefix(path, dir+string(filepath.Separator)) {
			rw.dropLocked(path)
		}
	}
}

func (rw *RepoWatcher) dropLocked(path string) {
	rw.used -= rw.cost[path]
	delete(rw.cost, path)
	delete(rw.owners, path)
}

// Unwatched returns the repositories that are too large to watch completely.
// Commits and branch changes in them are usually still reported, but edits
// need polling.
func (rw *RepoWatcher) Unwatched() []string {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	return slices.Sorted(maps.Keys(rw.partly))
}

// dir is a directory to watch and the files that watching it keeps open.
type dir struct {
	path string
	cost int
}

type tree struct {
	repo string
	dirs []dir
	cost int
}

// addAll watches the metadata of every repository, then as many working trees
// as fit in the budget, smallest first.
func (rw *RepoWatcher) addAll(repos []model.Repo) error {
	for _, repo := range repos {
		if err := rw.tolerate(repo.Path, rw.addMetadata(repo)); err != nil {
			return err
		}
	}
	trees := make([]tree, len(repos))
	var wg sync.WaitGroup
	for i, repo := range repos {
		wg.Go(func() { trees[i] = rw.list(repo.Path, repo.Path) })
	}
	wg.Wait()
	sort.SliceStable(trees, func(i, j int) bool { return trees[i].cost < trees[j].cost })
	for _, t := range trees {
		if err := rw.tolerate(t.repo, rw.addTree(t)); err != nil {
			return err
		}
	}
	return nil
}

// tolerate turns running out of watches into a repository that needs polling.
// Running out of file descriptors stays an error, since git needs them too.
func (rw *RepoWatcher) tolerate(repo string, err error) error {
	if !errors.Is(err, ErrTooManyFiles) && !errors.Is(err, syscall.ENOSPC) {
		return err
	}
	rw.mu.Lock()
	defer rw.mu.Unlock()
	rw.partly[repo] = true
	return nil
}

func (rw *RepoWatcher) addMetadata(repo model.Repo) error {
	if gitDir, ok := vcs.GitDir(repo.Path); ok {
		// Watch HEAD, the index and refs, but not the object store.
		common := vcs.GitCommonDir(gitDir)
		rw.addMeta(gitDir, common)
		if err := errors.Join(rw.addDir(gitDir, repo.Path, 0), rw.addDir(common, repo.Path, 0)); err != nil {
			return err
		}
		for _, refs := range []string{"heads", "remotes"} {
			if err := rw.addTree(rw.list(filepath.Join(common, "refs", refs), repo.Path)); err != nil {
				return err
			}
		}
	}
	if repo.VCS == model.JJ {
		if repoDir, ok := vcs.JJRepoDir(repo.Path); ok {
			rw.addMeta(repoDir)
			return rw.addDir(filepath.Join(repoDir, "op_heads", "heads"), repo.Path, 0)
		}
	}
	return nil
}

// list finds the directories to watch below root on behalf of repo.
func (rw *RepoWatcher) list(root, repo string) tree {
	t := tree{repo: repo}
	if root != repo && rw.skip(root) {
		return t
	}
	var mu sync.Mutex
	dirwalk.Walk(root, rw.skip, func(d dirwalk.Dir) {
		mu.Lock()
		defer mu.Unlock()
		t.dirs = append(t.dirs, dir{d.Path, d.Entries + 1})
		t.cost += d.Entries + 1
	})
	return t
}

func (rw *RepoWatcher) skip(path string) bool {
	// A nested repository reports its own changes.
	return filepath.Base(path) == ".git" || filepath.Base(path) == ".jj" || rw.repos[path] || rw.ignored(path)
}

// addTree watches all of a tree, or nothing if it doesn't fit in the budget.
func (rw *RepoWatcher) addTree(t tree) error {
	rw.mu.Lock()
	over := rw.budget > 0 && rw.used+t.cost > rw.budget
	rw.mu.Unlock()
	if over {
		return fmt.Errorf("%w (limit %d)", ErrTooManyFiles, rw.budget)
	}
	for _, d := range t.dirs {
		if err := rw.addDir(d.path, t.repo, d.cost); err != nil {
			return err
		}
	}
	return nil
}

func (rw *RepoWatcher) ignored(path string) bool {
	// Branches may be called "build" or "dist"; the rules are for working trees.
	sep := string(filepath.Separator)
	if strings.Contains(path, sep+".git"+sep) {
		return false
	}
	for _, root := range rw.roots {
		rel, err := filepath.Rel(root, path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+sep) {
			return rw.matcher.Match(rel)
		}
	}
	return rw.matcher.Match(filepath.Base(path))
}

// addDir watches one directory. A cost of 0 means that it isn't known yet.
func (rw *RepoWatcher) addDir(path, repo string, cost int) error {
	if cost == 0 && rw.budget > 0 {
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil //nolint:nilerr // vanished or unreadable
		}
		cost = len(entries) + 1
	}
	rw.mu.Lock()
	owners, known := rw.owners[path]
	switch {
	case slices.Contains(owners, repo):
		rw.mu.Unlock()
		return nil
	case !known && rw.budget > 0 && rw.used+cost > rw.budget:
		rw.mu.Unlock()
		return fmt.Errorf("%w (limit %d)", ErrTooManyFiles, rw.budget)
	}
	rw.owners[path] = append(owners, repo)
	if !known {
		rw.cost[path] = cost
		rw.used += cost
	}
	rw.mu.Unlock()
	if known {
		return nil
	}

	if err := rw.watcher.Add(path); err != nil {
		rw.mu.Lock()
		rw.dropLocked(path)
		rw.mu.Unlock()
		// Directories can vanish or be unreadable; that must not stop the rest.
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
			return nil
		}
		return err
	}
	return nil
}

// IsResourceLimitError reports whether watching failed because of a limit, in
// which case polling is the right fallback.
func IsResourceLimitError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrTooManyFiles) || errors.Is(err, syscall.EMFILE) ||
		errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ENOSPC) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "too many open files") ||
		strings.Contains(msg, "no space left on device") ||
		strings.Contains(msg, "user limit")
}
