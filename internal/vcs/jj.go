package vcs

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/echaouchna/git-scope/internal/model"
)

const (
	jjFieldSep = "\x1f"

	// jjUndescribed matches the placeholder commits jj creates on its own.
	jjUndescribed = `(empty() & description(exact:""))`

	jjLogTemplate    = `change_id.short(8) ++ " " ++ author.name() ++ " | " ++ if(description, description.first_line(), "(no description set)") ++ "\n"`
	jjAuthorTemplate = `author.name() ++ "\n"`
)

// jjStatusTemplate prints one record per commit. Only the working-copy commit
// needs its diff, which is the expensive part.
var jjStatusTemplate = strings.Join([]string{
	`if(current_working_copy, "@", "-")`,
	`change_id.shortest(8)`,
	`if(conflict, "1", "0")`,
	`if(divergent, "1", "0")`,
	`if(current_working_copy, self.diff().files().len(), "0")`,
	`if(current_working_copy, self.conflicted_files().len(), "0")`,
	`committer.timestamp().format("%s")`,
	`local_bookmarks.map(|b| b.name()).join(",")`,
	`if(self.contained_in("@-"), "1", "0")`,
}, ` ++ "\x1f" ++ `) + ` ++ "\n"`

var jjPendingOperation = regexp.MustCompile(`--no-integrate-operation was requested: ([0-9a-f]+)`)

// jjQuery reads from a jj repository without touching its operation log.
//
// jj normally records working-copy changes as an operation before it answers.
// --no-integrate-operation gives the same fresh answer but leaves the log and
// the working copy alone. Versions without that flag fall back to
// --ignore-working-copy, which is just as safe but only knows about changes up
// to the last jj command.
func jjQuery(dir string, args ...string) (stdout, stderr string, err error) {
	stdout, stderr, err = jjRun(dir, "--no-integrate-operation", args...)
	if err != nil && strings.Contains(stderr, "unexpected argument '--no-integrate-operation'") {
		return jjRun(dir, "--ignore-working-copy", args...)
	}
	return stdout, stderr, err
}

func jjRun(dir, mode string, args ...string) (stdout, stderr string, err error) {
	// Never sign the throwaway snapshot: that could prompt for a passphrase.
	global := []string{"--color=never", "--no-pager", `--config=signing.behavior="drop"`, mode}
	return query(dir, "jj", append(args, global...)...)
}

func jjStatus(dir string) (model.RepoStatus, error) {
	out, stderr, err := jjQuery(dir, "log", "--no-graph",
		"-r", "@ | @- | heads(::@ & bookmarks())", "-T", jjStatusTemplate)
	if err != nil {
		return model.RepoStatus{}, fmt.Errorf("jj log: %w", err)
	}
	status, bookmark := parseJJStatus(out)

	// Continue from the snapshot just taken instead of taking another.
	mode := "--ignore-working-copy"
	if m := jjPendingOperation.FindAllStringSubmatch(stderr, -1); len(m) > 0 {
		mode = "--at-operation=" + m[len(m)-1][1]
	}
	target := "trunk()"
	if bookmark != "" {
		target = "remote_bookmarks(exact:" + strconv.Quote(bookmark) + ")"
	}
	ahead := "(remote_bookmarks()..@ ~ " + jjUndescribed + ")"
	behind := "(@.." + target + ")"
	// Bookmarks elsewhere that no remote has.
	others := "(bookmarks() ~ ::@ ~ ::remote_bookmarks())"
	template := fmt.Sprintf(`if(self.contained_in(%q), "a") ++ if(self.contained_in(%q), "b") ++ if(remote_bookmarks.any(|b| b.remote() != "git"), "r") ++ "\x1f" ++ if(self.contained_in(%q), local_bookmarks.map(|b| b.name()).join(",")) ++ "\n"`, ahead, behind, others)
	out, _, err = jjRun(dir, mode, "log", "--no-graph",
		"-r", ahead+" | "+behind+" | "+others+" | latest(remote_bookmarks(), 1)", "-T", template)
	if err != nil {
		return status, fmt.Errorf("jj log: %w", err)
	}
	// Without a remote every commit would count as unpushed, which is noise.
	remote := false
	for _, line := range nonEmptyLines(out) {
		flags, names, _ := strings.Cut(line, jjFieldSep)
		remote = remote || strings.Contains(flags, "r")
		status.Ahead += strings.Count(flags, "a")
		status.Behind += strings.Count(flags, "b")
		if names != "" {
			status.UnpushedBranches = append(status.UnpushedBranches, strings.Split(names, ",")...)
		}
	}
	if !remote {
		// It may have a remote that nothing was pushed to yet.
		remotes, _, err := jjRun(dir, mode, "git", "remote", "list")
		remote = err == nil && strings.TrimSpace(remotes) != ""
	}
	if !remote {
		status.Ahead, status.Behind, status.UnpushedBranches = 0, 0, nil
	}
	slices.Sort(status.UnpushedBranches)
	return status, nil
}

// parseJJStatus parses jjStatusTemplate records and also returns the bookmark
// that ahead/behind counts should be compared with.
func parseJJStatus(out string) (status model.RepoStatus, bookmark string) {
	var names []string
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Split(line, jjFieldSep)
		if len(f) != 9 {
			continue
		}
		if f[7] != "" {
			names = append(names, strings.Split(f[7], ",")...)
		}
		// The working-copy commit is rewritten constantly, so the age of its
		// parent is the useful one.
		if t := parseUnix(f[6]); f[8] == "1" && t.After(status.LastCommit) {
			status.LastCommit = t
		}
		if f[0] != "@" {
			continue
		}
		status.ChangeID = f[1]
		status.Unstaged, _ = strconv.Atoi(f[4])
		status.Conflicts, _ = strconv.Atoi(f[5])
		if f[2] == "1" && status.Conflicts == 0 {
			status.Conflicts = 1
		}
		if f[3] == "1" {
			status.Operation = "divergent"
		}
	}
	status.IsDirty = status.Unstaged > 0 || status.Conflicts > 0
	status.Branch = status.ChangeID
	if len(names) > 0 {
		status.Branch = strings.Join(names, ",")
		bookmark = names[0]
	}
	return status, bookmark
}

func jjBookmarks(dir string) ([]string, error) {
	out, _, err := jjQuery(dir, "bookmark", "list", "-T", `if(!remote, name ++ "\n")`)
	if err != nil {
		return nil, fmt.Errorf("list bookmarks in %s: %w", dir, err)
	}
	return nonEmptyLines(out), nil
}

func jjLog(dir string, opts LogOptions, template string) ([]string, error) {
	scope := "::@"
	if opts.AllBranches {
		// Leave out what is only on a remote, because others pushed it.
		scope = "(all() ~ (::remote_bookmarks() ~ ::(bookmarks() | working_copies())))"
	}
	revset := fmt.Sprintf("%s & committer_date(after:%s) ~ root() ~ %s", scope, strconv.Quote(opts.Since), jjUndescribed)
	if author := strings.TrimSpace(opts.Author); author != "" {
		revset += " & author(substring:" + strconv.Quote(author) + ")"
	}
	args := []string{"log", "--no-graph", "-r", revset, "-T", template}
	if opts.Limit > 0 {
		args = append(args, "--limit", strconv.Itoa(opts.Limit))
	}
	out, _, err := jjQuery(dir, args...)
	if err != nil {
		return nil, fmt.Errorf("jj log: %w", err)
	}
	return nonEmptyLines(out), nil
}
