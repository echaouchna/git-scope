package standup

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/testrepo"
)

func TestNormalizeSince(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"": "24 hours ago", "24h": "24 hours ago", "3d": "3 days ago", "2W": "2 weeks ago",
		"yesterday": "yesterday", "0d": "0d", "h": "h",
	} {
		if got := NormalizeSince(in); got != want {
			t.Errorf("NormalizeSince(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCollectAndAuthors(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "active"))
	// Old commits and a clean tree: nothing to report.
	quiet := filepath.Join(root, "quiet")
	t.Setenv("GIT_COMMITTER_DATE", "2020-01-01T00:00:00Z")
	testrepo.Git(t, quiet)

	repos := scan.Repos(scan.Options{Roots: []string{root}})
	opts := Options{Since: "24h", AllBranches: true}
	entries := Collect(repos, opts)
	if len(entries) != 1 || entries[0].Repo.Name != "active" || len(entries[0].Commits) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
	authors, err := Authors(repos, opts)
	if err != nil || !slices.Equal(authors, []string{"Test User"}) {
		t.Fatalf("Authors = %v, %v", authors, err)
	}
	if got := (Options{Since: "3d", Author: "Jane"}).Title(); got != "Standup (3d, current branch, author: Jane)" {
		t.Fatalf("Title = %q", got)
	}
}
