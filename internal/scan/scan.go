// Package scan finds repositories and reads their status.
package scan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"

	"github.com/echaouchna/git-scope/internal/dirwalk"
	"github.com/echaouchna/git-scope/internal/ignore"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/paths"
	"github.com/echaouchna/git-scope/internal/vcs"
)

// systemDirs hold caches, settings, installed tools and synced copies, but not
// the user's own repositories. Scans never enter them, but a root may be one of
// them or lie inside one.
var systemDirs = ignore.New(
	// macOS/Linux system directories
	"Library", ".Trash", ".cache", ".local",
	// Package managers and runtimes
	".npm", ".yarn", ".pnpm", ".bun", ".cargo", ".rustup", ".go",
	".venv", ".pyenv", ".rbenv", ".nvm", ".sdkman",
	// Editors, whose extensions are often repositories
	".vscode", ".vscode-server", ".cursor", ".zed", ".idea", ".atom",
	// Shell and tool settings
	".oh-my-zsh", ".tmux", ".vim", ".emacs.d", ".gemini",
	// Containers and credentials
	".docker", ".kube", ".ssh", ".gnupg",
	// Cloud sync, which is slow and likely has duplicates
	"Google Drive", "OneDrive", "Dropbox", "iCloud",
)

// Options configures a scan.
type Options struct {
	Roots  []string
	Ignore []string
	// IncludeSubmodules also lists git submodules as repositories.
	IncludeSubmodules bool
}

// Repos finds the repositories under the roots and reads their status. The
// result is sorted by path and has no duplicates, even if roots overlap.
func Repos(opts Options) []model.Repo {
	var mu sync.Mutex
	repos := []model.Repo{}
	slots := make(chan struct{}, maxWorkers())

	vcs.LoadUnpushed()
	var wg sync.WaitGroup
	roots := discover(opts, func(dir string, info vcs.Info) {
		// Read statuses while the walk goes on.
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			repo := withStatus(model.Repo{Name: filepath.Base(dir), Path: dir, VCS: info.VCS, Worktree: info.Worktree})
			mu.Lock()
			defer mu.Unlock()
			repos = append(repos, repo)
		})
	})
	wg.Go(func() { _ = dirwalk.Save(roots...) }) // it only makes the next scan faster
	wg.Wait()
	vcs.SaveUnpushed()
	sort.Slice(repos, func(i, j int) bool { return repos[i].Path < repos[j].Path })
	return repos
}

// UnreadableRoots returns the roots that can't be scanned, for example because
// they don't exist or are on a disk that isn't mounted.
func UnreadableRoots(roots []string) []string {
	var bad []string
	for _, root := range roots {
		f, err := os.Open(paths.Resolve(root))
		if err == nil {
			_, err = f.ReadDir(1)
			_ = f.Close()
		}
		if err != nil && !errors.Is(err, io.EOF) {
			bad = append(bad, root)
		}
	}
	return bad
}

// Find returns the paths that Repos would, without reading any status.
func Find(opts Options) []string {
	var found []string
	discover(opts, func(dir string, _ vcs.Info) { found = append(found, dir) })
	sort.Strings(found)
	return found
}

// discover calls onRepo once for each repository, one at a time. It returns the
// roots with symlinks resolved.
func discover(opts Options, onRepo func(dir string, info vcs.Info)) []string {
	matcher := ignore.New(opts.Ignore...)
	var mu sync.Mutex
	seen := map[string]bool{} // roots may overlap
	roots := make([]string, len(opts.Roots))
	for i, root := range opts.Roots {
		roots[i] = paths.Resolve(root)
	}
	var walks sync.WaitGroup
	for _, root := range roots {
		walks.Go(func() {
			dirwalk.Load(root)
			walk(root, matcher, func(dir string) {
				info, ok := vcs.Detect(dir)
				if !ok || (info.Submodule && !opts.IncludeSubmodules) {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if seen[dir] {
					return
				}
				seen[dir] = true
				onRepo(dir, info)
			})
		})
	}
	walks.Wait()
	return roots
}

func withStatus(repo model.Repo) model.Repo {
	status, err := vcs.Status(repo)
	if err != nil {
		status.ScanError = err.Error()
	}
	repo.Status = status
	return repo
}

// walk calls onRepo for every directory under root that has a .git or .jj
// entry, possibly from several goroutines at once.
func walk(root string, matcher *ignore.Matcher, onRepo func(dir string)) {
	skip := func(path string) bool {
		rel, err := filepath.Rel(root, path)
		return err == nil && (systemDirs.Match(rel) || matcher.Match(rel))
	}
	dirwalk.Walk(root, skip, func(dir dirwalk.Dir) {
		if dir.HasRepo {
			onRepo(dir.Path)
		}
	})
}

// PrintJSON outputs the repos as formatted JSON.
func PrintJSON(w io.Writer, repos []model.Repo) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(repos); err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	return nil
}

// RefreshStatuses returns a copy of repos with up-to-date statuses.
func RefreshStatuses(repos []model.Repo) []model.Repo {
	out := make([]model.Repo, len(repos))
	Parallel(len(repos), func(i int) {
		out[i] = withStatus(repos[i])
	})
	return out
}

func maxWorkers() int {
	return max(4, min(32, runtime.NumCPU()*2))
}

// Parallel calls fn for 0..n-1 on a bounded number of goroutines.
func Parallel(n int, fn func(i int)) {
	workers := min(n, maxWorkers())
	next := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := range next {
				fn(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}
