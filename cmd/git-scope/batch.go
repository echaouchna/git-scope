package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/vcs"
)

type batchArgs struct {
	vcs.BatchOptions
	dirs   []string
	dryRun bool
	yes    bool
}

func parseBatchArgs(action vcs.Action, args []string, sel *selection) (batchArgs, error) {
	b := batchArgs{BatchOptions: vcs.BatchOptions{Action: action}}
	fs := newFlags(string(action))
	sel.addFlags(fs)
	for _, name := range []string{"n", "dry-run"} {
		fs.BoolVar(&b.dryRun, name, false, "")
	}
	for _, name := range []string{"y", "yes"} {
		fs.BoolVar(&b.yes, name, false, "")
	}
	for _, name := range []string{"i", "interactive"} {
		fs.BoolVar(&b.Interactive, name, false, "")
	}
	for _, name := range []string{"j", "jobs"} {
		fs.IntVar(&b.Workers, name, 0, "")
	}
	positional, err := parseMixed(fs, args)
	if err != nil {
		return b, err
	}
	if b.Workers < 0 {
		return b, fmt.Errorf("--jobs must be positive")
	}
	if action.NeedsBranch() {
		if len(positional) == 0 {
			return b, fmt.Errorf("%s requires a branch argument", action)
		}
		b.Branch, positional = positional[0], positional[1:]
	}
	b.dirs = positional
	// Report an invalid branch name before scanning.
	_, err = vcs.Commands(model.Git, action, b.Branch)
	return b, err
}

func runBatch(action vcs.Action, args []string, sel selection) error {
	opts, err := parseBatchArgs(action, args, &sel)
	if err != nil {
		return err
	}
	repos, err := sel.reposToChange(opts.dirs)
	if err != nil {
		return err
	}
	if len(repos) == 0 {
		fmt.Println("No repositories found.")
		return nil
	}
	plan := vcs.Plan(repos, opts.BatchOptions)
	if opts.dryRun {
		printPlan(os.Stdout, plan)
		return nil
	}
	// Fetching never changes local work, so there is nothing to confirm.
	if count := len(vcs.Runnable(plan)); !opts.yes && action != vcs.Fetch && count > 0 {
		printPlan(os.Stdout, plan)
		if err := confirm(os.Stdin, os.Stdout, count); err != nil {
			return err
		}
	}

	if opts.yes {
		printNotes(os.Stdout, plan)
	}

	// The commands run in process groups of their own, so they have to be
	// stopped before git-scope ends.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	return executeBatch(ctx, os.Stdout, plan, opts.BatchOptions)
}

func printPlan(w io.Writer, plan []vcs.Step) {
	for _, step := range plan {
		if step.Skip != "" {
			_, _ = fmt.Fprintf(w, "[%s] SKIP: %s\n", step.Repo.Path, step.Skip)
			continue
		}
		lines := make([]string, len(step.Commands))
		for i, argv := range step.Commands {
			lines[i] = vcs.FormatCommand(argv)
		}
		_, _ = fmt.Fprintf(w, "[%s] %s\n", step.Repo.Path, strings.Join(lines, " && "))
		for _, note := range step.Notes {
			_, _ = fmt.Fprintf(w, "  note: %s\n", note)
		}
	}
}

// printNotes prints what is worth knowing if the plan itself isn't shown.
func printNotes(w io.Writer, plan []vcs.Step) {
	for _, step := range plan {
		for _, note := range step.Notes {
			_, _ = fmt.Fprintf(w, "[%s] note: %s\n", step.Repo.Path, note)
		}
	}
}

func confirm(in io.Reader, out io.Writer, count int) error {
	_, _ = fmt.Fprintf(out, "\nRun this in %d repositories? [y/N]: ", count)
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && answer == "" {
		_, _ = fmt.Fprintln(out)
		return fmt.Errorf("no answer; use --yes to run without confirmation")
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	default:
		return fmt.Errorf("cancelled")
	}
}

// executeBatch prints each result as soon as its repository is done. Skipped
// repositories count as an error, so that scripts notice them.
func executeBatch(ctx context.Context, w io.Writer, plan []vcs.Step, opts vcs.BatchOptions) error {
	var mu sync.Mutex
	done, failed := 0, 0
	repos := vcs.Runnable(plan)
	skipped := len(plan) - len(repos)
	for _, step := range plan {
		if step.Skip != "" {
			_, _ = fmt.Fprintf(w, "[%s] SKIPPED: %s\n", step.Repo.Path, step.Skip)
		}
	}
	vcs.RunBatch(ctx, repos, opts, func(e vcs.Event) {
		mu.Lock()
		defer mu.Unlock()
		if !e.Done {
			if opts.Interactive {
				_, _ = fmt.Fprintf(w, "[%s] running...\n", e.Repo.Path)
			}
			return
		}
		done++
		result := "ok"
		if e.Err != nil {
			failed++
			result = "ERROR: " + e.Err.Error()
		}
		_, _ = fmt.Fprintf(w, "[%s] %s\n", e.Repo.Path, result)
		if e.Output != "" {
			_, _ = fmt.Fprintf(w, "  %s\n", strings.ReplaceAll(e.Output, "\n", "\n  "))
		}
	})

	_, _ = fmt.Fprintf(w, "\n%s: %d ok, %d failed, %d skipped, %d not run\n", opts.Action, done-failed, failed, skipped, len(repos)-done)
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("interrupted")
	case failed+skipped > 0:
		return fmt.Errorf("%d of %d repositories failed, %d skipped", failed, len(plan), skipped)
	}
	return nil
}
