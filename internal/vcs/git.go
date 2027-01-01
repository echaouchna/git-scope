package vcs

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/echaouchna/git-scope/internal/model"
)

func gitStatus(dir string) (model.RepoStatus, error) {
	out, _, err := query(dir, "git", "status", "--porcelain=v2", "--branch", "--show-stash")
	if err != nil {
		return model.RepoStatus{}, fmt.Errorf("git status: %w", err)
	}
	status := parseGitStatus(out)
	status.Operation = gitOperation(dir)
	status.LastCommit = gitCommitTime(dir, status.Commit)
	status.LastFetch = gitLastFetch(dir)
	addUnpushed(dir, &status)
	return status, nil
}

// parseGitStatus parses `git status --porcelain=v2 --branch --show-stash`.
func parseGitStatus(out string) model.RepoStatus {
	var status model.RepoStatus
	compared := false
	for line := range strings.SplitSeq(out, "\n") {
		if header, ok := strings.CutPrefix(line, "# "); ok {
			applyGitHeader(&status, header)
			compared = compared || strings.HasPrefix(header, "branch.ab ")
			continue
		}
		applyGitEntry(&status, line)
	}
	// git leaves out the comparison if the upstream doesn't exist.
	status.UpstreamGone = status.Upstream != "" && status.Commit != "" && !compared
	status.IsDirty = status.Staged+status.Unstaged+status.Untracked+status.Conflicts > 0
	return status
}

func applyGitHeader(status *model.RepoStatus, header string) {
	key, value, _ := strings.Cut(header, " ")
	switch key {
	case "branch.oid":
		if !strings.HasPrefix(value, "(") { // "(initial)": no commits yet
			status.Commit = value
		}
	case "branch.head":
		status.Branch = value
	case "branch.upstream":
		status.Upstream = value
	case "branch.ab":
		if ahead, behind, ok := parseAheadBehind(value); ok {
			status.Ahead, status.Behind = ahead, behind
		}
	case "stash":
		status.Stashes, _ = strconv.Atoi(value)
	}
}

// parseAheadBehind parses the "+N -M" value of a branch.ab header.
func parseAheadBehind(value string) (ahead, behind int, ok bool) {
	if _, err := fmt.Sscanf(value, "+%d -%d", &ahead, &behind); err != nil {
		return 0, 0, false
	}
	return ahead, behind, true
}

// applyGitEntry counts one file record: "1" changed, "2" renamed or copied,
// "u" unmerged, "?" untracked.
func applyGitEntry(status *model.RepoStatus, line string) {
	kind, rest, ok := strings.Cut(line, " ")
	if !ok {
		return
	}
	switch kind {
	case "1", "2":
		// XY: X is the staged state, Y the unstaged one; '.' means unchanged.
		if len(rest) < 2 {
			return
		}
		if rest[0] != '.' {
			status.Staged++
		}
		if rest[1] != '.' {
			status.Unstaged++
		}
	case "u":
		status.Conflicts++
	case "?":
		status.Untracked++
	}
}

// gitOperation names the operation left unfinished in a repository, if any.
func gitOperation(dir string) string {
	gitDir, ok := GitDir(dir)
	if !ok {
		return ""
	}
	for _, marker := range []struct{ file, name string }{
		{"rebase-merge", "rebase"},
		{"rebase-apply", "rebase"},
		{"MERGE_HEAD", "merge"},
		{"CHERRY_PICK_HEAD", "cherry-pick"},
		{"REVERT_HEAD", "revert"},
		{"BISECT_LOG", "bisect"},
	} {
		if _, err := os.Stat(filepath.Join(gitDir, marker.file)); err == nil {
			return marker.name
		}
	}
	return ""
}

func gitBranches(dir string) ([]string, error) {
	out, _, err := query(dir, "git", "for-each-ref", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return nil, fmt.Errorf("list branches in %s: %w", dir, err)
	}
	return nonEmptyLines(out), nil
}

func gitLog(dir string, opts LogOptions, format string) ([]string, error) {
	args := []string{"log", "--since=" + opts.Since, "--format=" + format}
	if opts.AllBranches {
		// Local branches only: --all would add what others pushed.
		args = append(args, "--branches")
		if opts.Detached {
			args = append(args, "HEAD")
		}
	}
	if author := strings.TrimSpace(opts.Author); author != "" {
		args = append(args, "--author="+author)
	}
	if opts.Limit > 0 {
		args = append(args, "--max-count="+strconv.Itoa(opts.Limit))
	}
	out, _, err := query(dir, "git", args...)
	if err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	return nonEmptyLines(out), nil
}

func parseUnix(s string) time.Time {
	sec, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}
