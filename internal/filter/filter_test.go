package filter

import (
	"strings"
	"testing"

	"github.com/echaouchna/git-scope/internal/model"
)

func TestMatch(t *testing.T) {
	t.Parallel()
	repos := []model.Repo{
		{Name: "payment-api", Path: "/work/payment-api", VCS: model.Git, Status: model.RepoStatus{Branch: "feat/refund", IsDirty: true, Ahead: 1}},
		{Name: "dirty-tools", Path: "/work/dirty-tools", VCS: model.Git, Status: model.RepoStatus{Branch: "main"}},
		{Name: "notes", Path: "/home/notes", VCS: model.JJ, Status: model.RepoStatus{Branch: "main", UnpushedBranches: []string{"x"}}},
	}
	for query, want := range map[string]string{
		"":                        "payment-api dirty-tools notes",
		"is:dirty":                "payment-api",
		"dirty":                   "dirty-tools", // a plain word is a name
		"is:dirty branch:feat/*":  "payment-api",
		"branch:feat":             "payment-api",
		"branch:*fund":            "payment-api",
		"branch:feat/*x":          "",
		"-is:dirty":               "dirty-tools notes",
		"-branch:main":            "payment-api",
		"is:unpushed":             "payment-api notes",
		"is:clean vcs:jj":         "notes",
		"path:/work/* -name:pay*": "dirty-tools",
		"pmt":                     "payment-api",
		"IS:Dirty Api":            "payment-api",
		"branch:":                 "payment-api dirty-tools notes",
		"foo:bar":                 "",
		"vcs":                     "",
		"name":                    "",
		"is":                      "dirty-tools", // fuzzily
		"path":                    "",
	} {
		f, err := Parse(query)
		if err != nil {
			t.Errorf("Parse(%q): %v", query, err)
		}
		var names []string
		for _, r := range f.Apply(repos) {
			names = append(names, r.Name)
		}
		if got := strings.Join(names, " "); got != want {
			t.Errorf("%q matches %q, want %q", query, got, want)
		}
	}
	for _, query := range []string{"branch:", "is:dirty branch:", "-path:", "IS:"} {
		if _, err := ParseStrict(query); err == nil {
			t.Errorf("ParseStrict(%q) should fail", query)
		}
	}
	if f, err := ParseStrict("is:dirty branch:feat/* api"); err != nil || len(f.Apply(repos)) != 1 {
		t.Errorf("ParseStrict: %v", err)
	}
	f, err := Parse("is:drity")
	if err == nil || !strings.Contains(err.Error(), "dirty") || len(f.Apply(repos)) != 0 {
		t.Errorf("a mistyped state should be an error and match nothing, got %v", err)
	}
	if f, err = Parse("-is:drity"); err == nil || len(f.Apply(repos)) != 0 {
		t.Errorf("so should a negated one, got %v", err)
	}
}
