// Package vcs hides the differences between git and jj (Jujutsu) repositories.
package vcs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/echaouchna/git-scope/internal/model"
)

// queryTimeout bounds every read-only command, so one repository on a dead
// network mount cannot block a whole scan.
const queryTimeout = 30 * time.Second

// Info describes a repository found on disk.
type Info struct {
	VCS       model.VCS
	Worktree  bool
	Submodule bool
}

// Detect reports which VCS manages dir. A colocated jj repository has both a
// .jj and a .git entry; it is treated as jj unless jj is not installed.
func Detect(dir string) (Info, bool) {
	gitInfo, hasGit := detectGit(dir)
	repoEntry, err := os.Stat(filepath.Join(dir, ".jj", "repo"))
	if err != nil {
		return gitInfo, hasGit
	}
	if hasGit && !hasBinary("jj") {
		return gitInfo, true
	}
	// Secondary workspaces have a file pointing at the main repository.
	return Info{VCS: model.JJ, Worktree: !repoEntry.IsDir()}, true
}

func detectGit(dir string) (Info, bool) {
	entry, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil {
		return Info{}, false
	}
	info := Info{VCS: model.Git}
	if entry.IsDir() {
		return info, true
	}
	gitDir, ok := GitDir(dir)
	if !ok {
		return Info{}, false
	}
	parent := filepath.Dir(gitDir)
	switch {
	case filepath.Base(parent) == "worktrees":
		info.Worktree = true
	case strings.Contains(filepath.ToSlash(gitDir), "/.git/modules/"):
		info.Submodule = true
	}
	return info, true
}

// GitDir returns the git directory of a working tree, following the "gitdir:"
// file used by linked worktrees and submodules.
func GitDir(dir string) (string, bool) {
	dotGit := filepath.Join(dir, ".git")
	entry, err := os.Stat(dotGit)
	if err != nil {
		return "", false
	}
	if entry.IsDir() {
		return dotGit, true
	}
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return "", false
	}
	target, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return "", false
	}
	return resolveFrom(dir, strings.TrimSpace(target)), true
}

// GitCommonDir returns the directory holding refs and objects, which linked
// worktrees share with their main repository.
func GitCommonDir(gitDir string) string {
	data, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return gitDir
	}
	return resolveFrom(gitDir, strings.TrimSpace(string(data)))
}

// JJRepoDir returns the shared repository directory of a jj workspace.
func JJRepoDir(dir string) (string, bool) {
	base := filepath.Join(dir, ".jj")
	repo := filepath.Join(base, "repo")
	entry, err := os.Stat(repo)
	if err != nil {
		return "", false
	}
	if entry.IsDir() {
		return repo, true
	}
	data, err := os.ReadFile(repo)
	if err != nil {
		return "", false
	}
	return resolveFrom(base, strings.TrimSpace(string(data))), true
}

// storeDir identifies the storage a repository shares with its worktrees.
func storeDir(repo model.Repo) string {
	if repo.VCS == model.JJ {
		if dir, ok := JJRepoDir(repo.Path); ok {
			return dir
		}
	}
	if gitDir, ok := GitDir(repo.Path); ok {
		return GitCommonDir(gitDir)
	}
	return repo.Path
}

func resolveFrom(base, target string) string {
	if !filepath.IsAbs(target) {
		target = filepath.Join(base, target)
	}
	return filepath.Clean(target)
}

// Status reads the current status of a repository without modifying it.
func Status(repo model.Repo) (model.RepoStatus, error) {
	if repo.VCS == model.JJ {
		return jjStatus(repo.Path)
	}
	return gitStatus(repo.Path)
}

// Branches lists local git branches or jj bookmarks.
func Branches(repo model.Repo) ([]string, error) {
	if repo.VCS == model.JJ {
		return jjBookmarks(repo.Path)
	}
	return gitBranches(repo.Path)
}

// LogOptions selects commits for Log and Authors.
type LogOptions struct {
	// Since is a date both tools understand, such as "3 days ago".
	Since string
	// AllBranches selects all local branches, not just the checked-out one.
	AllBranches bool
	// Detached means that HEAD is on no branch, and has to be added to them.
	Detached bool
	Author   string
	Limit    int
}

// Log returns commits formatted as "<id> <author> | <subject>".
func Log(repo model.Repo, opts LogOptions) ([]string, error) {
	opts.Detached = repo.Status.Branch == detachedHead
	if repo.VCS == model.JJ {
		return jjLog(repo.Path, opts, jjLogTemplate)
	}
	return gitLog(repo.Path, opts, "%h %an | %s")
}

// Authors returns the author of each selected commit, with repetitions.
func Authors(repo model.Repo, opts LogOptions) ([]string, error) {
	opts.Detached = repo.Status.Branch == detachedHead
	if repo.VCS == model.JJ {
		return jjLog(repo.Path, opts, jjAuthorTemplate)
	}
	return gitLog(repo.Path, opts, "%an")
}

func hasBinary(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// query runs a read-only command and returns its stdout and stderr.
func query(dir, name string, args ...string) (stdout, stderr string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	// Skip optional locks so background refreshes never get in the way of the
	// user's own git commands.
	cmd.Env = Env(dir, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	cmd.WaitDelay = time.Second
	isolateProcess(cmd)

	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err = cmd.Run()
	switch {
	case err == nil:
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		err = fmt.Errorf("%s %s timed out after %s", name, args[0], queryTimeout)
	case errors.Is(err, exec.ErrNotFound):
		err = fmt.Errorf("%s is not installed", name)
	default:
		if detail := firstLine(errOut.String()); detail != "" {
			err = errors.New(detail)
		}
	}
	return out.String(), errOut.String(), err
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

func nonEmptyLines(s string) []string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
