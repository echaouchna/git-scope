// Package filter selects repositories by a query such as
// "is:dirty branch:feat/* api".
package filter

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/echaouchna/git-scope/internal/model"
)

// states are the values of "is:".
var states = map[string]func(model.Repo) bool{
	"attention": func(r model.Repo) bool { return r.Status.NeedsAttention() },
	"clean":     func(r model.Repo) bool { return r.Status.IsClean() },
	"dirty":     func(r model.Repo) bool { return r.Status.IsDirty },
	"ahead":     func(r model.Repo) bool { return r.Status.Ahead > 0 },
	"behind":    func(r model.Repo) bool { return r.Status.Behind > 0 },
	"unpushed":  func(r model.Repo) bool { return r.Status.HasUnpushed() },
	"conflict":  func(r model.Repo) bool { return r.Status.Severity() == model.SeverityConflict },
	"error":     func(r model.Repo) bool { return r.Status.ScanError != "" },
	"stashed":   func(r model.Repo) bool { return r.Status.Stashes > 0 },
	"worktree":  func(r model.Repo) bool { return r.Worktree },
}

// texts are the keys that are compared with a text. "*" matches anything.
var texts = map[string]func(model.Repo) string{
	"branch": func(r model.Repo) string { return r.Status.Branch },
	"name":   func(r model.Repo) string { return r.Name },
	"path":   func(r model.Repo) string { return filepath.ToSlash(r.Path) },
	"vcs":    func(r model.Repo) string { return string(r.VCS) },
}

// Filter is a parsed query. Repositories must satisfy all of its terms.
type Filter struct {
	terms []func(model.Repo) bool
	words string
}

// ParseStrict is Parse for queries that are complete. A key without a value is
// an error: it usually comes from a shell variable that is not set, and would
// select more repositories than intended.
func ParseStrict(query string) (Filter, error) {
	for _, field := range strings.Fields(strings.ToLower(query)) {
		key, value, _ := strings.Cut(field, ":")
		if _, known := parseTerm(strings.TrimPrefix(key, "-"), value); known && value == "" && strings.HasSuffix(field, ":") {
			return Filter{}, fmt.Errorf("%q has no value", field)
		}
	}
	return Parse(query)
}

// Parse reads a query, which may still be typed: keys without a value are left
// out. If it has an unknown state, the filter that comes with the error matches
// nothing.
func Parse(query string) (Filter, error) {
	var f Filter
	var words []string
	var err error
	fields := strings.Fields(strings.ToLower(query))
	for _, field := range fields {
		key, value, keyed := strings.Cut(field, ":")
		key, negated := strings.CutPrefix(key, "-")
		term, known := parseTerm(key, value)
		switch {
		case !keyed || !known:
			words = append(words, field)
			continue
		case value == "": // still being typed
			continue
		case term == nil:
			names := make([]string, 0, len(states))
			for name := range states {
				names = append(names, name)
			}
			slices.Sort(names)
			err = fmt.Errorf("unknown state %q; use is: with one of %s", value, strings.Join(names, ", "))
			f.terms = append(f.terms, func(model.Repo) bool { return false })
			continue
		}
		f.terms = append(f.terms, func(r model.Repo) bool { return term(r) != negated })
	}
	f.words = strings.Join(words, " ")
	return f, err
}

func parseTerm(key, value string) (term func(model.Repo) bool, known bool) {
	if key == "is" {
		return states[value], true
	}
	text, ok := texts[key]
	if !ok {
		return nil, false
	}
	if !strings.Contains(value, "*") {
		return func(r model.Repo) bool { return strings.Contains(strings.ToLower(text(r)), value) }, true
	}
	pattern := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(value), `\*`, ".*") + "$")
	return func(r model.Repo) bool { return pattern.MatchString(strings.ToLower(text(r))) }, true
}

// Match reports whether the repository satisfies the query.
func (f Filter) Match(r model.Repo) bool {
	for _, term := range f.terms {
		if !term(r) {
			return false
		}
	}
	return f.words == "" || MatchWords(f.words, []Field{
		{Value: strings.ToLower(r.Name), Fuzzy: true},
		{Value: strings.ToLower(r.Status.Branch), Fuzzy: true},
		{Value: string(r.VCS)},
		{Value: strings.ToLower(filepath.ToSlash(r.Path))},
	})
}

// Apply returns the repositories that match.
func (f Filter) Apply(repos []model.Repo) []model.Repo {
	kept := []model.Repo{}
	for _, repo := range repos {
		if f.Match(repo) {
			kept = append(kept, repo)
		}
	}
	return kept
}

// Field is a lowercase text to search in.
type Field struct {
	Value string
	Fuzzy bool // the characters of a word may be spread out
}

// MatchWords reports whether every word of the query is in some field. Only a
// single word is matched fuzzily, or long paths would match almost anything.
func MatchWords(query string, fields []Field) bool {
	words := strings.Fields(query)
	for _, word := range words {
		if !slices.ContainsFunc(fields, func(f Field) bool {
			return strings.Contains(f.Value, word) || (len(words) == 1 && f.Fuzzy && isSubsequence(word, f.Value))
		}) {
			return false
		}
	}
	return len(words) > 0
}

func isSubsequence(query, value string) bool {
	rest := []rune(query)
	for _, r := range value {
		if len(rest) > 0 && r == rest[0] {
			rest = rest[1:]
		}
	}
	return len(rest) == 0
}
