package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/standup"
)

func runStatus(args []string, sel selection) error {
	fs := newFlags("status")
	sel.addFlags(fs)
	all := fs.Bool("all", false, "")
	dirs, err := parseMixed(fs, args)
	if err != nil {
		return err
	}
	repos, err := sel.repos(dirs)
	if err != nil {
		return err
	}
	return printStatus(os.Stdout, repos, *all)
}

func printStatus(w io.Writer, repos []model.Repo, all bool) error {
	attention := 0
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, r := range repos {
		if r.Status.NeedsAttention() {
			attention++
		} else if !all {
			continue
		}
		detail := strings.Join(strings.Fields(r.Status.SyncLabel()+" "+r.Status.ChangesLabel()), " ")
		if branches := r.Status.UnpushedBranches; len(branches) > 0 {
			detail += " (unpushed: " + strings.Join(branches, ", ") + ")"
		}
		if r.Status.ScanError != "" {
			detail = r.Status.ScanError
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.Status.StateLabel(), r.Name, r.Status.Branch, detail, r.Path)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "%d of %d repositories need attention\n", attention, len(repos))
	return err
}

// parseStandupArgs reads "[period] [directories...]" and the options.
type standupArgs struct {
	standup.Options
	dirs   []string
	format string
}

func parseStandupArgs(args []string, sel *selection) (standupArgs, error) {
	opts := standupArgs{Options: standup.Options{Since: "24h"}}
	fs := newFlags("standup")
	sel.addFlags(fs)
	fs.StringVar(&opts.format, "format", "text", "")
	current := fs.Bool("current-branch", false, "")
	_ = fs.Bool("all-branches", true, "")
	fs.StringVar(&opts.Author, "author", "", "")
	dirs, err := parseMixed(fs, args)
	if err != nil {
		return opts, err
	}
	switch opts.format {
	case "text":
		opts.Limit = standup.DefaultLimit
	case "markdown", "json":
	default:
		return opts, fmt.Errorf("unknown format %q; use text, markdown or json", opts.format)
	}
	opts.AllBranches = !*current
	opts.Author = strings.TrimSpace(opts.Author)
	if len(dirs) > 0 {
		// "standup ~/code" is a directory, "standup 3d" a period.
		if _, err := resolveDir(dirs[0]); err != nil {
			opts.Since, dirs = dirs[0], dirs[1:]
		}
	}
	opts.dirs = dirs
	return opts, nil
}

func runStandup(args []string, sel selection) error {
	parsed, err := parseStandupArgs(args, &sel)
	if err != nil {
		return err
	}
	opts := parsed.Options
	repos, err := sel.repos(parsed.dirs)
	if err != nil {
		return err
	}
	switch parsed.format {
	case "markdown":
		return standup.WriteMarkdown(os.Stdout, opts, standup.Collect(repos, opts))
	case "json":
		return standup.WriteJSON(os.Stdout, opts, standup.Collect(repos, opts))
	}
	if len(repos) == 0 {
		fmt.Println("No repositories found.")
		return nil
	}

	fmt.Printf("%s\n\n", colorize("1;36", opts.Title()+" — "+time.Now().Format("2006-01-02")))
	entries := standup.Collect(repos, opts)
	if len(entries) == 0 {
		fmt.Println("No changes in discovered repositories for the selected period.")
		return nil
	}
	for _, entry := range entries {
		printStandupEntry(entry)
	}
	fmt.Println(colorize("1;32", fmt.Sprintf("Summary: %d/%d repos have recent activity", len(entries), len(repos))))
	return nil
}

func printStandupEntry(e standup.Entry) {
	status := e.Repo.Status
	fmt.Println(colorize("1;35", "• "+e.Repo.Name))
	fmt.Println("  " + colorize("2;37", e.Repo.Path))
	if status.Branch != "" {
		line := "  " + colorize("36", "branch: "+status.Branch)
		if sync := status.SyncLabel(); sync != "" {
			line += "  " + colorize("34", "["+sync+"]")
		}
		fmt.Println(line)
	}
	if dirty := standup.DirtySummary(status); dirty != "" {
		fmt.Println("  " + colorize("33", dirty))
	}
	if len(e.Commits) > 0 {
		fmt.Println("  " + colorize("32", "commits:"))
		for _, commit := range e.Commits {
			fmt.Println("    " + colorize("32", "+") + " " + commit)
		}
	}
	if e.Err != nil {
		fmt.Println("  " + colorize("31", "warning: "+e.Err.Error()))
	}
	fmt.Println()
}

// colorize adds color, unless NO_COLOR is set or the output is not a terminal.
func colorize(code, value string) string {
	info, err := os.Stdout.Stat()
	if os.Getenv("NO_COLOR") != "" || err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return value
	}
	return "\x1b[" + code + "m" + value + "\x1b[0m"
}

// runScanAll scans the home directory, skipping places that usually hold
// third-party repositories.
func runScanAll() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find home directory: %w", err)
	}
	fmt.Printf("🔍 Scanning %s. This may take a while...\n\n", home)
	repos := scan.Repos(scan.Options{
		Roots: []string{home},
		Ignore: []string{
			"node_modules", ".next", "dist", "build", "target", ".output", "vendor",
			".config", ".sublime-text",
		},
	})
	if err := printStatus(os.Stdout, repos, false); err != nil {
		return err
	}
	fmt.Println("\n💡 To choose the directories to scan, run: git-scope init")
	return nil
}
