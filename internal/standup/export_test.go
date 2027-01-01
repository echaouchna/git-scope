package standup

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/echaouchna/git-scope/internal/model"
)

func TestExport(t *testing.T) {
	t.Parallel()
	entries := []Entry{{
		Repo:    model.Repo{Name: "my_repo", Path: "/x/my_repo", Status: model.RepoStatus{Branch: "main", IsDirty: true, Unstaged: 2}},
		Commits: []string{"abc123 Jane Doe | fix *all* | the things"},
	}}
	opts := Options{Since: "24h", AllBranches: true}
	var out bytes.Buffer
	if err := WriteMarkdown(&out, opts, entries); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`### my\_repo (main)`, "- fix \\*all\\* \\| the things (Jane Doe, `abc123`)", "Uncommitted changes: `~2`"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("markdown lacks %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	if err := WriteJSON(&out, opts, entries); err != nil {
		t.Fatal(err)
	}
	var report struct{ Repos []exportedRepo }
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if got := report.Repos[0].Commits[0]; got != (exportedCommit{"abc123", "Jane Doe", "fix *all* | the things"}) {
		t.Errorf("json commit = %+v", got)
	}
	out.Reset()
	if err := WriteJSON(&out, opts, nil); err != nil || !strings.Contains(out.String(), `"repos": []`) {
		t.Errorf("empty report: %v\n%s", err, out.String())
	}
}
