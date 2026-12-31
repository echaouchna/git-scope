// Package fswatch reports which repositories changed on disk.
package fswatch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/echaouchna/git-scope/internal/ignore"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/vcs"
	"github.com/fsnotify/fsnotify"
)

// debounce groups bursts of events, such as a checkout, into one report.
const debounce = 200 * time.Millisecond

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
	}

	// Deepest first, so a nested repository owns its own directories.
	sorted := append([]model.Repo{}, repos...)
	sort.SliceStable(sorted, func(i, j int) bool { return len(sorted[i].Path) > len(sorted[j].Path) })
	for _, repo := range sorted {
		if err := rw.addRepo(repo); err != nil {
			_ = rw.Close()
			return nil, err
		}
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
func canAffectStatus(event fsnotify.Event) bool {
	const relevant = fsnotify.Write | fsnotify.Create | fsnotify.Remove | fsnotify.Rename
	if event.Op&relevant == 0 {
		return false
	}
	// Lock files come and go with every command; the real change follows.
	if name := filepath.Base(event.Name); name == ".git" || name == ".jj" || strings.HasSuffix(name, ".lock") {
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

// handle records an event and reports whether it can affect a status.
func (rw *RepoWatcher) handle(event fsnotify.Event) bool {
	if !canAffectStatus(event) {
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
				if err := rw.addTree(event.Name, owner); err != nil {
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

func (rw *RepoWatcher) addRepo(repo model.Repo) error {
	if gitDir, ok := vcs.GitDir(repo.Path); ok {
		// Watch HEAD, the index and refs, but not the object store.
		common := vcs.GitCommonDir(gitDir)
		if err := errors.Join(rw.addDir(gitDir, repo.Path), rw.addDir(common, repo.Path)); err != nil {
			return err
		}
		for _, refs := range []string{"heads", "remotes"} {
			if err := rw.addTree(filepath.Join(common, "refs", refs), repo.Path); err != nil {
				return err
			}
		}
	}
	if repo.VCS == model.JJ {
		if repoDir, ok := vcs.JJRepoDir(repo.Path); ok {
			if err := rw.addDir(filepath.Join(repoDir, "op_heads", "heads"), repo.Path); err != nil {
				return err
			}
		}
	}
	return rw.addTree(repo.Path, repo.Path)
}

func (rw *RepoWatcher) addTree(root, repo string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if name := d.Name(); name == ".git" || name == ".jj" {
			return filepath.SkipDir
		}
		if path != repo {
			// A nested repository reports its own changes.
			if rw.ownedByOther(path, repo) || rw.ignored(path) {
				return filepath.SkipDir
			}
		}
		return rw.addDir(path, repo)
	})
}

func (rw *RepoWatcher) ownedByOther(path, repo string) bool {
	if !strings.HasPrefix(path, repo+string(filepath.Separator)) {
		return false // shared metadata outside the working tree
	}
	rw.mu.Lock()
	defer rw.mu.Unlock()
	for _, owner := range rw.owners[path] {
		if owner == path {
			return true
		}
	}
	return false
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

func (rw *RepoWatcher) addDir(path, repo string) error {
	rw.mu.Lock()
	owners, known := rw.owners[path]
	for _, owner := range owners {
		if owner == repo {
			rw.mu.Unlock()
			return nil
		}
	}
	rw.owners[path] = append(owners, repo)
	rw.mu.Unlock()
	if known {
		return nil
	}

	if rw.budget > 0 {
		if entries, err := os.ReadDir(path); err == nil {
			rw.mu.Lock()
			rw.cost[path] = len(entries) + 1
			rw.used += rw.cost[path]
			over := rw.used > rw.budget
			rw.mu.Unlock()
			if over {
				return fmt.Errorf("%w (limit %d)", ErrTooManyFiles, rw.budget)
			}
		}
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
