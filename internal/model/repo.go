package model

import "time"

// VCS identifies which tool drives a repository.
type VCS string

const (
	Git VCS = "git"
	JJ  VCS = "jj"
)

// RepoStatus contains the working-copy status of a repository.
type RepoStatus struct {
	// Branch is the git branch, or the nearest jj bookmark.
	Branch string `json:"branch"`
	// ChangeID is the short jj change ID of the working-copy commit.
	ChangeID string `json:"change_id,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	// UpstreamGone means that Upstream was deleted, or not pushed yet.
	UpstreamGone bool `json:"upstream_gone,omitempty"`
	// Ahead counts commits to push. Without an upstream, these are the commits
	// that are on no remote, provided there is one.
	Ahead  int `json:"ahead"`
	Behind int `json:"behind"`
	Staged int `json:"staged"`
	// Unstaged counts modified files. In jj, which has no index, it counts
	// every file changed in the working-copy commit.
	Unstaged  int `json:"unstaged"`
	Untracked int `json:"untracked"`
	Conflicts int `json:"conflicts"`
	Stashes   int `json:"stashes"`
	// UnpushedBranches are other branches with commits that are on no remote.
	UnpushedBranches []string `json:"unpushed_branches,omitempty"`
	// StaleBranches are the same, but their upstream was deleted. They were
	// probably merged, so they need no attention.
	StaleBranches []string `json:"stale_branches,omitempty"`
	// Operation is an unfinished operation such as "rebase" or "merge".
	Operation  string    `json:"operation,omitempty"`
	Commit     string    `json:"commit,omitempty"` // checked-out git commit
	LastCommit time.Time `json:"last_commit"`
	LastFetch  time.Time `json:"last_fetch,omitzero"` // git only
	IsDirty    bool      `json:"is_dirty"`
	ScanError  string    `json:"scan_error,omitempty"`
}

// Repo represents a repository with its metadata and status.
type Repo struct {
	Name string `json:"name"`
	Path string `json:"path"`
	VCS  VCS    `json:"vcs"`
	// Worktree is true for linked git worktrees and secondary jj workspaces.
	Worktree bool       `json:"worktree,omitempty"`
	Status   RepoStatus `json:"status"`
}

// Severity ranks how urgently a repository needs a look; higher is worse.
type Severity int

const (
	SeverityClean Severity = iota
	SeverityOutOfSync
	SeverityDirty
	SeverityConflict
	SeverityError
)

// Severity returns the most urgent condition that applies.
func (s RepoStatus) Severity() Severity {
	switch {
	case s.ScanError != "":
		return SeverityError
	case s.Conflicts > 0 || s.Operation != "":
		return SeverityConflict
	case s.IsDirty:
		return SeverityDirty
	case s.HasUnpushed() || s.Behind > 0:
		return SeverityOutOfSync
	default:
		return SeverityClean
	}
}

// HasUnpushed reports whether any branch has commits to push.
func (s RepoStatus) HasUnpushed() bool {
	return s.Ahead > 0 || len(s.UnpushedBranches) > 0
}

// NeedsAttention reports whether anything is pending in the repository.
func (s RepoStatus) NeedsAttention() bool {
	return s.Severity() > SeverityClean
}

// IsClean reports whether the status is known and the working copy is unchanged.
func (s RepoStatus) IsClean() bool {
	return s.Severity() <= SeverityOutOfSync
}
