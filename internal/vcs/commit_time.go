package vcs

import (
	"bufio"
	"compress/zlib"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// commitTimes remembers commit dates by ID. A commit never changes, so entries
// never expire.
var commitTimes sync.Map // string -> time.Time

// gitCommitTime returns the date of a commit. Starting git is what makes a
// scan slow, so it is only asked if the commit is neither known nor loose.
func gitCommitTime(dir, id string) time.Time {
	if id == "" {
		return time.Time{}
	}
	if t, ok := commitTimes.Load(id); ok {
		return t.(time.Time)
	}
	t, ok := looseCommitTime(dir, id)
	if !ok {
		out, _, err := query(dir, "git", "log", "-1", "--format=%ct", id)
		if err != nil {
			return time.Time{}
		}
		t = parseUnix(out)
	}
	if !t.IsZero() {
		commitTimes.Store(id, t)
	}
	return t
}

// RememberCommitTime stores a known date, such as one from an earlier run.
func RememberCommitTime(id string, t time.Time) {
	if id != "" && !t.IsZero() {
		commitTimes.Store(id, t)
	}
}

// looseCommitTime reads the date from a commit that git has not packed yet.
func looseCommitTime(dir, id string) (time.Time, bool) {
	gitDir, ok := GitDir(dir)
	if !ok || len(id) < 40 {
		return time.Time{}, false
	}
	f, err := os.Open(filepath.Join(GitCommonDir(gitDir), "objects", id[:2], id[2:]))
	if err != nil {
		return time.Time{}, false
	}
	defer func() { _ = f.Close() }()
	z, err := zlib.NewReader(f)
	if err != nil {
		return time.Time{}, false
	}
	defer func() { _ = z.Close() }()
	return parseCommitTime(z)
}

// parseCommitTime finds the "committer Name <mail> 1700000000 +0100" header.
func parseCommitTime(r io.Reader) (time.Time, bool) {
	lines := bufio.NewReader(io.LimitReader(r, 1<<20))
	for {
		line, err := lines.ReadString('\n')
		if err != nil || line == "\n" {
			return time.Time{}, false
		}
		if value, ok := strings.CutPrefix(line, "committer "); ok {
			fields := strings.Fields(value[strings.LastIndex(value, ">")+1:])
			if len(fields) == 0 {
				return time.Time{}, false
			}
			t := parseUnix(fields[0])
			return t, !t.IsZero()
		}
	}
}
