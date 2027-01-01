package vcs

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/echaouchna/git-scope/internal/model"
)

const detailCommits = 10

// Details is what is worth knowing about a single repository, but too slow to
// read for all of them.
type Details struct {
	Files   []string // "<state> <path>", as git and jj print them
	Commits []Commit
}

// Commit is one line of a repository's history.
type Commit struct {
	ID      string
	Subject string
	Time    time.Time
}

// ReadDetails lists the changed files and the latest commits.
func ReadDetails(repo model.Repo) (Details, error) {
	var files, commits string
	var err error
	if repo.VCS == model.JJ {
		files, _, err = jjQuery(repo.Path, "diff", "--summary")
		if err != nil {
			return Details{}, fmt.Errorf("jj diff: %w", err)
		}
		commits, _, err = jjQuery(repo.Path, "log", "--no-graph", "--limit", strconv.Itoa(detailCommits),
			"-r", "::@ ~ root() ~ "+jjUndescribed, "-T",
			`change_id.short(8) ++ "\x1f" ++ committer.timestamp().format("%s") ++ "\x1f" ++ if(description, description.first_line(), "(no description set)") ++ "\n"`)
	} else {
		files, _, err = query(repo.Path, "git", "-c", "core.quotePath=false", "-c", "color.status=never", "status", "--porcelain")
		if err != nil {
			return Details{}, fmt.Errorf("git status: %w", err)
		}
		if repo.Status.Commit != "" {
			commits, _, err = query(repo.Path, "git", "log", "--max-count="+strconv.Itoa(detailCommits), "--format=%h%x1f%ct%x1f%s")
		}
	}
	if err != nil {
		return Details{}, fmt.Errorf("%s log: %w", repo.VCS, err)
	}
	return Details{Files: splitLines(files), Commits: parseCommits(commits)}, nil
}

func parseCommits(out string) []Commit {
	var commits []Commit
	for _, line := range splitLines(out) {
		if f := strings.SplitN(line, jjFieldSep, 3); len(f) == 3 {
			commits = append(commits, Commit{ID: f[0], Time: parseUnix(f[1]), Subject: f[2]})
		}
	}
	return commits
}

// splitLines keeps leading spaces, which are part of git's file states.
func splitLines(s string) []string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimRight(line, "\r"); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
