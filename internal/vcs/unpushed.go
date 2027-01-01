package vcs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/echaouchna/git-scope/internal/model"
)

// gitRefs are the tips of the local and the remote-tracking branches.
type gitRefs struct {
	heads   map[string]string // branch name -> commit
	remotes map[string]bool   // commits
	// opaque means that the refs are stored in a format only git reads.
	opaque bool
	print  [sha256.Size]byte // changes whenever a ref or the configuration does
}

type unpushedResult struct {
	Print    string   `json:"print"` // identifies the state of the branches
	Ahead    int      `json:"ahead,omitempty"`
	Branches []string `json:"branches,omitempty"`
	Stale    []string `json:"stale,omitempty"`
}

// unpushedCache holds the last answer for each repository.
var unpushedCache sync.Map // directory -> unpushedResult

// addUnpushed finds commits that are on no remote, which `git status` only
// knows about if the checked-out branch has an upstream. git is only started if
// some branch is not exactly where a remote branch is.
func addUnpushed(dir string, status *model.RepoStatus) {
	gitDir, ok := GitDir(dir)
	if !ok {
		return
	}
	common := GitCommonDir(gitDir)
	refs := readRefs(common)
	if len(refs.remotes) == 0 && !hasRemote(dir, common) {
		return // there is nowhere to push to
	}
	tracked := status.Upstream != "" && !status.UpstreamGone
	checkHead := !tracked && status.Commit != "" && !refs.remotes[status.Commit]
	// Linked worktrees share their branches, so only the main one lists them.
	checkOthers := gitDir == common && refs.othersDiffer(status.Branch)
	if !checkHead && !checkOthers {
		return
	}

	sum := sha256.Sum256(fmt.Appendf(refs.print[:], "%s\n%s\n%v", status.Commit, status.Branch, tracked))
	key := hex.EncodeToString(sum[:])
	result, ok := unpushedCache.Load(dir)
	if !ok || result.(unpushedResult).Print != key {
		fresh, err := readUnpushed(dir, *status, checkHead, checkOthers)
		if err != nil {
			return
		}
		fresh.Print = key
		unpushedCache.Store(dir, fresh)
		unpushedChanged.Store(true)
		result = fresh
	}
	unpushed := result.(unpushedResult)
	if checkHead {
		status.Ahead = unpushed.Ahead
	}
	status.UnpushedBranches, status.StaleBranches = unpushed.Branches, unpushed.Stale
}

// hasRemote reports whether a remote is configured. It may have no branches yet,
// as when the repository was never pushed. git is only asked if the
// configuration may contain one.
func hasRemote(dir, common string) bool {
	config, err := os.ReadFile(filepath.Join(common, "config"))
	if text := strings.ToLower(string(config)); err != nil || (!strings.Contains(text, "[remote") && !strings.Contains(text, "[include")) {
		return false
	}
	out, _, err := query(dir, "git", "config", "--get-regexp", `^remote\..*\.(push)?url$`)
	return err == nil && strings.TrimSpace(out) != ""
}

func readUnpushed(dir string, status model.RepoStatus, head, others bool) (result unpushedResult, err error) {
	if head {
		if result.Ahead, err = countUnpushed(dir); err != nil {
			return result, err
		}
	}
	if others {
		result.Branches, result.Stale, err = unpushedBranches(dir, status.Branch)
	}
	return result, err
}

func countUnpushed(dir string) (int, error) {
	out, _, err := query(dir, "git", "rev-list", "--count", "HEAD", "--not", "--remotes")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// unpushedBranches lists the branches, except the current one, with commits that
// are on no remote. Those whose upstream was deleted are listed separately:
// usually they were merged, by squashing, and then left behind.
func unpushedBranches(dir, current string) (branches, stale []string, err error) {
	out, _, err := query(dir, "git", "rev-list", "--branches", "--not", "--remotes")
	if err != nil {
		return nil, nil, err
	}
	// If any commit of a branch is on no remote, then its last one isn't either.
	unpushed := map[string]bool{}
	for _, commit := range nonEmptyLines(out) {
		unpushed[commit] = true
	}
	if len(unpushed) == 0 {
		return nil, nil, nil
	}
	if out, _, err = query(dir, "git", "for-each-ref", "--format=%(objectname) %(refname)", "refs/heads"); err != nil {
		return nil, nil, err
	}
	args := []string{"for-each-ref", "--format=%(upstream:track,nobracket) %(refname)"}
	fixed := len(args)
	for _, line := range nonEmptyLines(out) {
		if commit, ref, _ := strings.Cut(line, " "); unpushed[commit] && ref != "refs/heads/"+current {
			args = append(args, ref)
		}
	}
	if len(args) == fixed {
		return nil, nil, nil
	}
	if out, _, err = query(dir, "git", args...); err != nil {
		return nil, nil, err
	}
	for _, line := range nonEmptyLines(out) {
		track, name, ok := strings.Cut(line, "refs/heads/")
		switch {
		case !ok:
		case strings.TrimSpace(track) == "gone":
			stale = append(stale, name)
		default:
			branches = append(branches, name)
		}
	}
	return branches, stale, nil
}

// othersDiffer reports whether a branch other than the given one is not
// exactly where a remote branch is.
func (r gitRefs) othersDiffer(current string) bool {
	if r.opaque {
		return true
	}
	for name, commit := range r.heads {
		if name != current && !r.remotes[commit] {
			return true
		}
	}
	return false
}

// readRefs reads the branches without starting git.
func readRefs(common string) gitRefs {
	refs := gitRefs{heads: map[string]string{}, remotes: map[string]bool{}}
	hash := sha256.New()
	if info, err := os.Stat(filepath.Join(common, "config")); err == nil {
		_, _ = fmt.Fprintln(hash, info.ModTime().UnixNano(), info.Size())
	}
	if tables, err := os.ReadFile(filepath.Join(common, "reftable", "tables.list")); err == nil {
		refs.opaque = true
		_, _ = hash.Write(tables)
		refs.print = [sha256.Size]byte(hash.Sum(nil))
		return refs
	}
	remotes := map[string]string{} // by name, since loose refs replace packed ones
	add := func(name, commit string) {
		if branch, ok := strings.CutPrefix(name, "refs/heads/"); ok {
			refs.heads[branch] = commit
		} else if strings.HasPrefix(name, "refs/remotes/") {
			remotes[name] = commit
		}
	}
	packed, _ := os.ReadFile(filepath.Join(common, "packed-refs"))
	_, _ = hash.Write(packed)
	for line := range strings.SplitSeq(string(packed), "\n") {
		// "<commit> <name>", and "^<commit>" for the target of a tag.
		if commit, name, ok := strings.Cut(line, " "); ok && commit != "#" {
			add(name, commit)
		}
	}
	readLooseRefs(common, func(name, commit string) {
		_, _ = fmt.Fprintln(hash, name, commit)
		add(name, commit)
	})
	for _, commit := range remotes {
		refs.remotes[commit] = true
	}
	refs.print = [sha256.Size]byte(hash.Sum(nil))
	return refs
}

func readLooseRefs(common string, add func(name, commit string)) {
	for _, kind := range []string{"heads", "remotes"} {
		_ = filepath.WalkDir(filepath.Join(common, "refs", kind), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || strings.HasSuffix(path, ".lock") {
				return nil //nolint:nilerr // refs may disappear at any time
			}
			data, err := os.ReadFile(path)
			commit := strings.TrimSpace(string(data))
			if err != nil || strings.HasPrefix(commit, "ref:") {
				return nil //nolint:nilerr // see above
			}
			if rel, err := filepath.Rel(common, path); err == nil {
				add(filepath.ToSlash(rel), commit)
			}
			return nil
		})
	}
}

// gitLastFetch returns when git last fetched, or zero if it never did.
func gitLastFetch(dir string) time.Time {
	gitDir, ok := GitDir(dir)
	if !ok {
		return time.Time{}
	}
	var last time.Time
	for _, dir := range []string{gitDir, GitCommonDir(gitDir)} {
		if info, err := os.Stat(filepath.Join(dir, "FETCH_HEAD")); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}
