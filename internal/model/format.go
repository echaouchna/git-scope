package model

import (
	"fmt"
	"strings"
)

// StateLabel names the most urgent condition, for example "Dirty".
func (s RepoStatus) StateLabel() string {
	switch s.Severity() {
	case SeverityError:
		return "Error"
	case SeverityConflict:
		if s.Conflicts > 0 {
			return "Conflict"
		}
		return strings.ToUpper(s.Operation[:1]) + s.Operation[1:]
	case SeverityDirty:
		return "Dirty"
	default:
		return "Clean"
	}
}

// SyncLabel shows commits to push and pull, and the number of other branches
// with commits to push, for example "↑2 ↓1 ⇡3".
func (s RepoStatus) SyncLabel() string {
	var parts []string
	if s.Ahead > 0 {
		parts = append(parts, fmt.Sprintf("↑%d", s.Ahead))
	}
	if s.Behind > 0 {
		parts = append(parts, fmt.Sprintf("↓%d", s.Behind))
	}
	if n := len(s.UnpushedBranches); n > 0 {
		parts = append(parts, fmt.Sprintf("⇡%d", n))
	}
	return strings.Join(parts, " ")
}

// ChangesLabel summarises files as "+staged ~modified ?untracked !conflicts".
func (s RepoStatus) ChangesLabel() string {
	var parts []string
	for _, c := range []struct {
		sign  string
		count int
	}{{"!", s.Conflicts}, {"+", s.Staged}, {"~", s.Unstaged}, {"?", s.Untracked}} {
		if c.count > 0 {
			parts = append(parts, fmt.Sprintf("%s%d", c.sign, c.count))
		}
	}
	return strings.Join(parts, " ")
}
