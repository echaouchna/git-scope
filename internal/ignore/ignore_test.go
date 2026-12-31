package ignore

import "testing"

func TestMatch(t *testing.T) {
	t.Parallel()

	m := New(
		"node_modules",
		"glob:*.cache",
		"path:vendor/github.com",
		"path:third_party/*/gen",
		"regex:^tmp-",
		"/^build-[0-9]+$/",
		// Invalid or empty rules are skipped rather than matching everything.
		"regex:[", "/[/", "", "exact:", "path:/",
	)
	if len(m.rules) != 6 {
		t.Fatalf("expected 6 valid rules, got %d", len(m.rules))
	}
	for rel, want := range map[string]bool{
		"apps/api/node_modules":     true,
		"apps/api/foo-node_modules": false,
		"apps/api/build.cache":      true,
		"vendor/github.com":         true,
		"vendor/github.com/org":     true,
		"other/vendor/github.com":   false,
		"third_party/foo/gen":       true,
		"tmp-work":                  true,
		"build-42":                  true,
		"apps/api/src":              false,
	} {
		if got := m.Match(rel); got != want {
			t.Errorf("Match(%q) = %v, want %v", rel, got, want)
		}
	}
}
