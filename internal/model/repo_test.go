package model

import "testing"

func TestLabelsAndSeverity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		status               RepoStatus
		state, sync, changes string
		attention, clean     bool
	}{
		{RepoStatus{}, "Clean", "", "", false, true},
		{RepoStatus{Ahead: 2, Behind: 1}, "Clean", "↑2 ↓1", "", true, true},
		{RepoStatus{Staged: 1, Unstaged: 2, Untracked: 3, IsDirty: true}, "Dirty", "", "+1 ~2 ?3", true, false},
		{RepoStatus{Conflicts: 1, IsDirty: true, Operation: "merge"}, "Conflict", "", "!1", true, false},
		{RepoStatus{Operation: "rebase"}, "Rebase", "", "", true, false},
		{RepoStatus{ScanError: "boom"}, "Error", "", "", true, false},
	} {
		s := tc.status
		if s.StateLabel() != tc.state || s.SyncLabel() != tc.sync || s.ChangesLabel() != tc.changes ||
			s.NeedsAttention() != tc.attention || s.IsClean() != tc.clean {
			t.Errorf("%+v: got %q %q %q attention=%v clean=%v", s, s.StateLabel(), s.SyncLabel(), s.ChangesLabel(), s.NeedsAttention(), s.IsClean())
		}
	}
}
