// Package scan finds repositories and reads their status.
package scan

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/echaouchna/git-scope/internal/ignore"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/vcs"
)

// alwaysIgnored are system and tool directories that never hold the user's
// own repositories.
var alwaysIgnored = []string{
	// macOS/Linux system directories
	"Library", ".Trash", ".cache", ".local",
	// Package managers & runtimes
	".npm", ".yarn", ".pnpm", ".bun", ".cargo", ".rustup", ".go",
	".venv", ".pyenv", ".rbenv", ".nvm", ".sdkman",
	// IDE extensions (contain third-party repos, not your code)
	".vscode", ".vscode-server", ".cursor", ".zed", ".idea", ".atom",
	// Shell & tools configs
	".oh-my-zsh", ".tmux", ".vim", ".emacs.d", ".gemini",
	// Docker/Cloud
	".docker", ".kube", ".ssh", ".gnupg",
	// Cloud sync (slow and likely duplicates)
	"Google Drive", "OneDrive", "Dropbox", "iCloud",
}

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
	matcher := ignore.New(append(append([]string{}, alwaysIgnored...), opts.Ignore...)...)

	var mu sync.Mutex
	found := map[string]model.Repo{}
	var wg sync.WaitGroup
	for _, root := range opts.Roots {
		wg.Go(func() {
			walk(resolveRoot(root), matcher, func(dir string) {
				info, ok := vcs.Detect(dir)
				if !ok || (info.Submodule && !opts.IncludeSubmodules) {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				found[dir] = model.Repo{
					Name:     filepath.Base(dir),
					Path:     dir,
					VCS:      info.VCS,
					Worktree: info.Worktree,
				}
			})
		})
	}
	wg.Wait()

	repos := make([]model.Repo, 0, len(found))
	for _, repo := range found {
		repos = append(repos, repo)
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Path < repos[j].Path })
	return RefreshStatuses(repos)
}

// walk calls onRepo for every directory under root that has a .git or .jj entry.
func walk(root string, matcher *ignore.Matcher, onRepo func(dir string)) {
	// Errors are skipped: unreadable directories and missing roots are normal.
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		// .git is a file in linked worktrees and submodules.
		if name := d.Name(); name == ".git" || name == ".jj" {
			onRepo(filepath.Dir(path))
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		// The root was chosen explicitly, so ignore rules don't apply to it.
		if !d.IsDir() || path == root {
			return nil
		}
		if rel, err := filepath.Rel(root, path); err == nil && matcher.Match(rel) {
			return filepath.SkipDir
		}
		return nil
	})
}

// resolveRoot expands a root to an absolute path. WalkDir does not follow a
// root that is itself a symlink, so that case is resolved here.
func resolveRoot(root string) string {
	if root == "~" || strings.HasPrefix(root, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			root = filepath.Join(home, strings.TrimPrefix(root, "~"))
		}
	}
	root = os.ExpandEnv(root)
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if info, err := os.Lstat(root); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			root = resolved
		}
	}
	return root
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
		repo := repos[i]
		status, err := vcs.Status(repo)
		if err != nil {
			status.ScanError = err.Error()
		}
		repo.Status = status
		out[i] = repo
	})
	return out
}

// Parallel calls fn for 0..n-1 on a bounded number of goroutines.
func Parallel(n int, fn func(i int)) {
	workers := min(n, max(4, min(32, runtime.NumCPU()*2)))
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
