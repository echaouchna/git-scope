// Package ignore implements the directory ignore rules used for scanning and
// watching.
package ignore

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

type ruleKind int

const (
	ruleExact ruleKind = iota
	ruleGlob
	rulePath
	ruleRegex
)

type rule struct {
	kind    ruleKind
	pattern string
	regex   *regexp.Regexp
}

// Matcher decides which directories to skip.
type Matcher struct {
	rules []rule
}

// New compiles patterns. Supported forms are:
//   - name or exact:name for an exact directory name
//   - glob:pattern for a directory-name glob
//   - path:pattern for a root-relative path or subtree
//   - regex:expr or /expr/ for a match on the name or relative path
//
// Empty and invalid patterns are skipped.
func New(patterns ...string) *Matcher {
	m := &Matcher{}
	for _, pattern := range patterns {
		if r, ok := parseRule(strings.TrimSpace(pattern)); ok {
			m.rules = append(m.rules, r)
		}
	}
	return m
}

func parseRule(p string) (rule, bool) {
	r := rule{kind: ruleExact, pattern: p}
	if prefix, value, ok := strings.Cut(p, ":"); ok {
		value = strings.TrimSpace(value)
		switch prefix {
		case "exact":
			r.pattern = value
		case "glob":
			r = rule{kind: ruleGlob, pattern: value}
		case "path":
			r = rule{kind: rulePath, pattern: cleanPath(value)}
		case "regex":
			r = rule{kind: ruleRegex, pattern: value}
		}
	} else if len(p) > 2 && strings.HasPrefix(p, "/") && strings.HasSuffix(p, "/") {
		r = rule{kind: ruleRegex, pattern: p[1 : len(p)-1]}
	}
	if r.pattern == "" {
		return rule{}, false
	}
	if r.kind == ruleRegex {
		re, err := regexp.Compile(r.pattern)
		if err != nil {
			return rule{}, false
		}
		r.regex = re
	}
	return r, true
}

// Match reports whether a directory is ignored, given its path relative to the
// scanned root.
func (m *Matcher) Match(relPath string) bool {
	rel := cleanPath(relPath)
	name := path.Base(rel)
	for _, r := range m.rules {
		if r.match(name, rel) {
			return true
		}
	}
	return false
}

func (r rule) match(name, rel string) bool {
	switch r.kind {
	case ruleExact:
		return name == r.pattern
	case ruleGlob:
		ok, _ := path.Match(r.pattern, name)
		return ok
	case rulePath:
		if rel == r.pattern || strings.HasPrefix(rel, r.pattern+"/") {
			return true
		}
		ok, _ := path.Match(r.pattern, rel)
		return ok
	case ruleRegex:
		return r.regex.MatchString(name) || r.regex.MatchString(rel)
	}
	return false
}

func cleanPath(p string) string {
	p = strings.Trim(filepath.ToSlash(strings.ReplaceAll(p, `\`, "/")), "/")
	if p == "." {
		return ""
	}
	return p
}
