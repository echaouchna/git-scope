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

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/vcs"
)

type batchArgs struct {
	vcs.BatchOptions
	dirs   []string
	dryRun bool
	yes    bool
}

func parseBatchArgs(action vcs.Action, args []string) (batchArgs, error) {
	b := batchArgs{BatchOptions: vcs.BatchOptions{Action: action}}
	fs := newFlags(string(action))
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

func runBatch(action vcs.Action, args []string, configPath string) error {
	opts, err := parseBatchArgs(action, args)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(configPath, opts.dirs)
	if err != nil {
		return err
	}
	repos := scan.Repos(cfg.ScanOptions())
	if len(repos) == 0 {
		fmt.Println("No repositories found.")
		return nil
	}
	if opts.dryRun {
		return printPlan(os.Stdout, repos, opts.BatchOptions)
	}
	// Fetching never changes local work, so there is nothing to confirm.
	if !opts.yes && action != vcs.Fetch {
		if err := printPlan(os.Stdout, repos, opts.BatchOptions); err != nil {
			return err
		}
		if err := confirm(os.Stdin, os.Stdout, len(repos)); err != nil {
			return err
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return executeBatch(ctx, os.Stdout, repos, opts.BatchOptions)
}

func printPlan(w io.Writer, repos []model.Repo, opts vcs.BatchOptions) error {
	for _, repo := range repos {
		commands, err := vcs.Commands(repo.VCS, opts.Action, opts.Branch)
		if err != nil {
			return err
		}
		lines := make([]string, len(commands))
		for i, argv := range commands {
			lines[i] = vcs.FormatCommand(argv)
		}
		_, _ = fmt.Fprintf(w, "[%s] %s\n", repo.Path, strings.Join(lines, " && "))
	}
	return nil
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

// executeBatch prints each result as soon as its repository is done.
func executeBatch(ctx context.Context, w io.Writer, repos []model.Repo, opts vcs.BatchOptions) error {
	var mu sync.Mutex
	done, failed := 0, 0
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

	_, _ = fmt.Fprintf(w, "\n%s: %d ok, %d failed, %d not run\n", opts.Action, done-failed, failed, len(repos)-done)
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("interrupted")
	case failed > 0:
		return fmt.Errorf("%d of %d repositories failed", failed, len(repos))
	}
	return nil
}
