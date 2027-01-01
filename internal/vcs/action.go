package vcs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/echaouchna/git-scope/internal/model"
)

// Action is an operation that can run across many repositories.
type Action string

const (
	Fetch        Action = "fetch"
	PullRebase   Action = "pull-rebase"
	Push         Action = "push"
	Switch       Action = "switch"
	CreateBranch Action = "create-branch"
	Merge        Action = "merge-no-ff"
)

// NeedsBranch reports whether the action takes a branch or bookmark name.
func (a Action) NeedsBranch() bool {
	return a == Switch || a == CreateBranch || a == Merge
}

// Timeout is the time one repository may take.
func (a Action) Timeout() time.Duration {
	if a == Fetch || a == PullRebase || a == Push {
		return 60 * time.Second
	}
	return 45 * time.Second
}

// Commands returns the command lines that perform the action, in order.
func Commands(kind model.VCS, action Action, branch string) ([][]string, error) {
	branch = strings.TrimSpace(branch)
	if action.NeedsBranch() {
		if branch == "" {
			return nil, fmt.Errorf("branch is required for %s", action)
		}
		if strings.HasPrefix(branch, "-") {
			return nil, fmt.Errorf("invalid branch name %q", branch)
		}
	}
	commands := gitCommands
	if kind == model.JJ {
		commands = jjCommands
	}
	if result := commands(action, branch); result != nil {
		return result, nil
	}
	return nil, fmt.Errorf("unknown action %q", action)
}

func gitCommands(action Action, branch string) [][]string {
	switch action {
	case Fetch:
		return [][]string{{"git", "fetch", "--all", "--prune"}}
	case PullRebase:
		return [][]string{{"git", "pull", "--rebase"}}
	case Push:
		return [][]string{{"git", "push"}}
	case Switch:
		return [][]string{{"git", "switch", branch}}
	case CreateBranch:
		return [][]string{{"git", "switch", "-c", branch}}
	case Merge:
		return [][]string{{"git", "merge", "--no-ff", "--no-edit", branch}}
	}
	return nil
}

func jjCommands(action Action, branch string) [][]string {
	name := strconv.Quote(branch)
	// Prefer the local bookmark and fall back to one that only exists remotely.
	target := fmt.Sprintf("coalesce(bookmarks(exact:%s), remote_bookmarks(exact:%s))", name, name)
	switch action {
	case Fetch:
		return [][]string{{"jj", "git", "fetch", "--all-remotes"}}
	case PullRebase:
		return [][]string{
			{"jj", "git", "fetch", "--all-remotes"},
			{"jj", "rebase", "--branch", "@", "--onto", "trunk()"},
		}
	case Push:
		return [][]string{{"jj", "git", "push"}}
	case Switch:
		return [][]string{{"jj", "new", target}}
	case CreateBranch:
		return [][]string{{"jj", "bookmark", "create", branch, "--revision", "@"}}
	case Merge:
		// Skip an untouched working-copy commit rather than merging it.
		current := "coalesce(@ ~ " + jjUndescribed + ", @-)"
		return [][]string{{"jj", "new", current, target, "--message", "Merge " + branch}}
	}
	return nil
}

// FormatCommand renders a command line for display.
func FormatCommand(argv []string) string {
	parts := make([]string, len(argv))
	for i, arg := range argv {
		if arg == "" || strings.ContainsAny(arg, " \"'()|&~$") {
			arg = "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
		}
		parts[i] = arg
	}
	return strings.Join(parts, " ")
}

// Event reports progress of a batch: once when a repository starts, and once
// when it is done.
type Event struct {
	Repo   model.Repo
	Done   bool
	Output string
	Err    error
}

// BatchOptions configures RunBatch.
type BatchOptions struct {
	Action Action
	Branch string
	// Workers limits parallelism; 0 picks a default.
	Workers int
	// Interactive runs one repository at a time attached to the terminal and
	// without a timeout, so that tools can prompt for credentials.
	Interactive bool
}

// WorkerCount returns the default parallelism for a number of repositories.
func WorkerCount(repos int) int {
	return min(repos, max(4, min(16, runtime.GOMAXPROCS(0)*2)))
}

// RunBatch performs an action on every repository and calls onEvent from
// multiple goroutines. It returns when all started work has finished.
func RunBatch(ctx context.Context, repos []model.Repo, opts BatchOptions, onEvent func(Event)) {
	workers := opts.Workers
	if workers <= 0 {
		workers = WorkerCount(len(repos))
	}
	if opts.Interactive {
		workers = 1
	}

	// Worktrees share refs, so commands on the same storage must not overlap.
	locks := make(map[string]*sync.Mutex)
	for _, repo := range repos {
		locks[storeDir(repo)] = &sync.Mutex{}
	}

	jobs := make(chan model.Repo)
	var wg sync.WaitGroup
	for range min(workers, len(repos)) {
		wg.Go(func() {
			for repo := range jobs {
				lock := locks[storeDir(repo)]
				lock.Lock()
				if ctx.Err() == nil {
					onEvent(Event{Repo: repo})
					output, err := runAction(ctx, repo, opts)
					onEvent(Event{Repo: repo, Done: true, Output: output, Err: err})
				}
				lock.Unlock()
			}
		})
	}
feed:
	for _, repo := range repos {
		select {
		case jobs <- repo:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
}

func runAction(ctx context.Context, repo model.Repo, opts BatchOptions) (string, error) {
	commands, err := Commands(repo.VCS, opts.Action, opts.Branch)
	if err != nil {
		return "", err
	}
	// Check again right before the change, however old the plan is.
	if err := checkIdentity(repo); err != nil {
		return "", err
	}
	if opts.Action != Fetch {
		if err := checkUnchanged(repo); err != nil {
			return "", err
		}
	}
	timeout := opts.Action.Timeout()
	if !opts.Interactive {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	var out bytes.Buffer
	for _, argv := range commands {
		cmd := actionCommand(ctx, repo.Path, argv, opts.Interactive)
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err = cmd.Run(); err != nil {
			if ctx.Err() != nil {
				killProcess(cmd)
			}
			break
		}
	}
	output := strings.TrimSpace(out.String())
	switch {
	case err == nil:
		return output, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return output, fmt.Errorf("timed out after %s; check the network and credentials", timeout)
	case ctx.Err() != nil:
		return output, errors.New("cancelled")
	default:
		return output, err
	}
}

func actionCommand(ctx context.Context, dir string, argv []string, interactive bool) *exec.Cmd {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = Env(dir)
	if interactive {
		cmd.Stdin = os.Stdin
		return cmd
	}
	cmd.Env = Env(dir, "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = 2 * time.Second
	isolateProcess(cmd)
	return cmd
}
