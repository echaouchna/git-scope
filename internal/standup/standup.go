// Package standup summarises recent work across repositories.
package standup

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/vcs"
)

// DefaultLimit is the number of commits listed for each repository on screen.
const DefaultLimit = 5

// Options selects what a report covers.
type Options struct {
	// Since is a period such as "24h", "3d" or "2w", or any date git accepts.
	Since       string
	AllBranches bool
	Author      string
	// Limit is the number of commits to list for each repository; 0 lists all.
	Limit int
}

// Entry is one repository with recent commits or uncommitted changes.
type Entry struct {
	Repo    model.Repo
	Commits []string
	Err     error
}

// Title describes the report, for example "Standup (24h, all branches)".
func (o Options) Title() string {
	scope := "current branch"
	if o.AllBranches {
		scope = "all branches"
	}
	title := fmt.Sprintf("Standup (%s, %s", o.Since, scope)
	if o.Author != "" {
		title += ", author: " + o.Author
	}
	return title + ")"
}

func (o Options) logOptions(limit int) vcs.LogOptions {
	return vcs.LogOptions{
		Since:       NormalizeSince(o.Since),
		AllBranches: o.AllBranches,
		Author:      o.Author,
		Limit:       limit,
	}
}

// Collect returns the active repositories, sorted by path.
func Collect(repos []model.Repo, opts Options) []Entry {
	all := make([]Entry, len(repos))
	scan.Parallel(len(repos), func(i int) {
		commits, err := vcs.Log(repos[i], opts.logOptions(opts.Limit))
		all[i] = Entry{Repo: repos[i], Commits: commits, Err: err}
	})

	var active []Entry
	for _, e := range all {
		if len(e.Commits) > 0 || e.Repo.Status.IsDirty || e.Err != nil {
			active = append(active, e)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].Repo.Path < active[j].Repo.Path })
	return active
}

// Authors lists everyone with commits in the period. If some repositories
// fail, it returns the names it found together with the errors.
func Authors(repos []model.Repo, opts Options) ([]string, error) {
	groups := make([][]string, len(repos))
	errs := make([]error, len(repos))
	scan.Parallel(len(repos), func(i int) {
		groups[i], errs[i] = vcs.Authors(repos[i], opts.logOptions(0))
	})

	seen := map[string]bool{}
	names := []string{}
	for _, group := range groups {
		for _, name := range group {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return names, errors.Join(errs...)
}

// DirtySummary describes uncommitted changes, or returns "" if there are none.
func DirtySummary(s model.RepoStatus) string {
	if !s.IsDirty {
		return ""
	}
	summary := fmt.Sprintf("dirty: staged=%d modified=%d untracked=%d", s.Staged, s.Unstaged, s.Untracked)
	if s.Conflicts > 0 {
		summary += fmt.Sprintf(" conflicts=%d", s.Conflicts)
	}
	return summary
}

// NormalizeSince expands "24h", "3d" and "2w" to a date git and jj understand.
// Anything else is passed through.
func NormalizeSince(input string) string {
	value := strings.ToLower(strings.TrimSpace(input))
	if value == "" {
		return "24 hours ago"
	}
	units := map[byte]string{'h': "hours", 'd': "days", 'w': "weeks"}
	unit, ok := units[value[len(value)-1]]
	n, err := strconv.Atoi(value[:len(value)-1])
	if !ok || err != nil || n <= 0 {
		return input
	}
	return fmt.Sprintf("%d %s ago", n, unit)
}
