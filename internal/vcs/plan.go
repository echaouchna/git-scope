package vcs

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/echaouchna/git-scope/internal/model"
)

const detachedHead = "(detached)"

// Step is what an action would do in one repository.
type Step struct {
	Repo     model.Repo
	Commands [][]string
	// Skip is why the action can't work here. Such repositories are left out.
	Skip string
	// Notes say what to expect that the user may not, such as a failure that
	// depends on their settings.
	Notes []string
}

// Plan checks every repository before an action changes any of them. It only
// reads. The command line and the dashboard both run what it returns.
func Plan(repos []model.Repo, opts BatchOptions) []Step {
	steps := make([]Step, len(repos))
	slots := make(chan struct{}, max(1, WorkerCount(len(repos))))
	var wg sync.WaitGroup
	for i, repo := range repos {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			steps[i] = planStep(repo, opts)
		})
	}
	wg.Wait()
	planSharedBranches(steps, opts)
	return steps
}

// Runnable returns the repositories of a plan that are not skipped.
func Runnable(steps []Step) []model.Repo {
	var repos []model.Repo
	for _, step := range steps {
		if step.Skip == "" {
			repos = append(repos, step.Repo)
		}
	}
	return repos
}

func planStep(repo model.Repo, opts BatchOptions) Step {
	step := Step{Repo: repo}
	var err error
	if step.Commands, err = Commands(repo.VCS, opts.Action, opts.Branch); err == nil {
		err = checkIdentity(repo)
	}
	if err != nil {
		step.Skip = err.Error()
		return step
	}
	if opts.Action == Fetch {
		return step
	}
	if repo.Status.Branch == "" {
		if repo.Status, err = Status(repo); err != nil {
			step.Skip = err.Error()
			return step
		}
		step.Repo = repo // checkUnchanged compares with this status
	}
	status, branch := repo.Status, strings.TrimSpace(opts.Branch)
	if opts.Action == Push && len(status.UnpushedBranches) > 0 {
		step.Notes = append(step.Notes, PushLeaves(status))
	}
	if repo.VCS == model.JJ {
		if opts.Action == CreateBranch {
			step.Skip = bookmarkBlocker(repo.Path, branch)
		}
		return step
	}
	if step.Skip = stateBlocker(status, opts.Action); step.Skip == "" && opts.Action.NeedsBranch() {
		step.Skip = branchBlocker(repo.Path, status, opts.Action, branch)
	}
	if note := stateNote(status, opts.Action); note != "" {
		step.Notes = append(step.Notes, note)
	}
	return step
}

// PushLeaves says which branches a push doesn't include.
func PushLeaves(s model.RepoStatus) string {
	return "this pushes only what is checked out; still unpushed: " + strings.Join(s.UnpushedBranches, ", ")
}

// stateBlocker says why the state of the working tree rules out an action.
func stateBlocker(s model.RepoStatus, action Action) string {
	if action == Push {
		return ""
	}
	switch {
	case s.Operation != "" && s.Operation != "bisect":
		return "a " + s.Operation + " is in progress"
	case s.Conflicts > 0:
		return "it has unresolved conflicts"
	case action != PullRebase:
		return ""
	case s.Branch == detachedHead:
		return "no branch is checked out"
	case s.Upstream == "":
		return s.Branch + " has no upstream to pull from"
	}
	return ""
}

func stateNote(s model.RepoStatus, action Action) string {
	switch {
	case action == PullRebase && s.Staged+s.Unstaged > 0:
		return "it has uncommitted changes, so this fails unless rebase.autoStash is set"
	case action == Push && s.Branch == detachedHead:
		return "no branch is checked out, so this fails with git's default settings"
	case action == Push && s.Upstream == "":
		return s.Branch + " has no upstream, so this fails unless push.autoSetupRemote is set"
	}
	return ""
}

// branchBlocker says why the action can't use the branch. When git can't tell,
// the action goes ahead and reports the error itself.
func branchBlocker(dir string, s model.RepoStatus, action Action, branch string) string {
	if action == Merge {
		if _, _, err := query(dir, "git", "rev-parse", "--verify", "--quiet", branch+"^{commit}"); err != nil {
			return "it has no branch " + branch
		}
		return ""
	}
	local, remote, worktree, err := findBranch(dir, branch)
	if err != nil {
		return ""
	}
	switch {
	case action == CreateBranch && local:
		return "it already has a branch " + branch
	case action == CreateBranch || strings.Contains(branch, "@{"):
		return ""
	case !local && !remote:
		return "it has no branch " + branch
	case worktree != "" && s.Branch != branch:
		return branch + " is checked out in " + worktree
	}
	return ""
}

// findBranch reports whether a branch exists here or on a remote, and which
// worktree has it checked out.
func findBranch(dir, branch string) (local, remote bool, worktree string, err error) {
	out, _, err := query(dir, "git", "for-each-ref", "--format=%(refname)\t%(worktreepath)", "refs/heads", "refs/remotes")
	var candidates []string
	for line := range strings.SplitSeq(out, "\n") {
		name, path, _ := strings.Cut(line, "\t")
		if name == "refs/heads/"+branch {
			local, worktree = true, strings.TrimSpace(path)
		}
		if name, ok := strings.CutPrefix(name, "refs/remotes/"); ok && strings.HasSuffix(name, "/"+branch) {
			candidates = append(candidates, name)
		}
	}
	if local || len(candidates) == 0 {
		return local, false, worktree, err
	}
	// "origin/feat/main" is a branch feat/main, unless a remote is "origin/feat".
	remotes, _, err := query(dir, "git", "remote")
	for _, name := range nonEmptyLines(remotes) {
		remote = remote || slices.Contains(candidates, name+"/"+branch)
	}
	return local, remote, worktree, err
}

func bookmarkBlocker(dir, name string) string {
	names, err := jjBookmarks(dir)
	if err != nil {
		return ""
	}
	if slices.Contains(names, name) {
		return "it already has a bookmark " + name
	}
	return ""
}

// planSharedBranches handles worktrees of one repository. They share their
// branches, so only the first can create one, or have it checked out.
func planSharedBranches(steps []Step, opts BatchOptions) {
	if opts.Action != CreateBranch && opts.Action != Switch {
		return
	}
	first := map[string]string{}
	for i := range steps {
		step := &steps[i]
		if step.Skip != "" || (step.Repo.VCS == model.JJ && opts.Action == Switch) {
			continue
		}
		store := storeDir(step.Repo)
		other, taken := first[store]
		if !taken {
			first[store] = step.Repo.Path
			continue
		}
		step.Skip = fmt.Sprintf("it shares its branches with %s, which gets %s", other, strings.TrimSpace(opts.Branch))
	}
}

// checkIdentity makes sure that commands in the directory of a repository act
// on that repository, and not on one that contains it.
func checkIdentity(repo model.Repo) error {
	info, ok := Detect(repo.Path)
	if !ok {
		return errors.New("it is not a repository any more")
	}
	if info.VCS != repo.VCS {
		return fmt.Errorf("it is a %s repository now; rescan first", info.VCS)
	}
	if repo.VCS == model.JJ {
		return nil // jj stops at the .jj directory that Detect found
	}
	prefix, _, err := query(repo.Path, "git", "rev-parse", "--show-prefix")
	if err != nil {
		return fmt.Errorf("the repository is broken: %w", err)
	}
	if strings.TrimSpace(prefix) != "" {
		return errors.New("the repository is broken; git would use the one around it")
	}
	return nil
}

// checkUnchanged makes sure that the repository still has the commit and the
// branch checked out that the user saw. Otherwise a merge meant for one branch
// could go into another.
func checkUnchanged(repo model.Repo) error {
	planned := repo.Status
	if repo.VCS == model.JJ {
		if planned.ChangeID == "" {
			return nil
		}
		out, _, err := jjQuery(repo.Path, "log", "--no-graph", "-r", "@", "-T", "change_id")
		if err != nil {
			return err
		}
		if !strings.HasPrefix(strings.TrimSpace(out), planned.ChangeID) {
			return errors.New("not run: another change was checked out since it was planned")
		}
		return nil
	}
	if planned.Branch == "" {
		return nil
	}
	branch := detachedHead
	if name, _, err := query(repo.Path, "git", "symbolic-ref", "--quiet", "HEAD"); err == nil {
		branch = strings.TrimPrefix(strings.TrimSpace(name), "refs/heads/")
	}
	if branch != planned.Branch {
		return fmt.Errorf("not run: it was planned for %s, but %s is checked out now", planned.Branch, branch)
	}
	// Without any commit this fails and prints nothing.
	commit, _, _ := query(repo.Path, "git", "rev-parse", "--verify", "--quiet", "HEAD")
	if strings.TrimSpace(commit) != planned.Commit {
		return fmt.Errorf("not run: %s has other commits than when it was planned", branch)
	}
	return nil
}
