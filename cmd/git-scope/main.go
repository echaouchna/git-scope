package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/echaouchna/git-scope/internal/app"
	"github.com/echaouchna/git-scope/internal/browser"
	"github.com/echaouchna/git-scope/internal/paths"
	"github.com/echaouchna/git-scope/internal/vcs"
)

const issuesURL = "https://github.com/echaouchna/git-scope/issues"

const usageText = `git-scope v%s — See the status of all your git and jj repositories

Usage:
  git-scope [-config file] [-group name] [command] [options] [directories...]

Look:
  (default)      Open the dashboard
  status         List repositories that need attention (--all for every one)
  scan           Print repositories as JSON
  scan-all       Scan your whole home directory and print a summary
  standup        Summarise recent work (default period: 24h, all local branches)
                 --format text, markdown or json
  pick           Choose a repository and print its path: cd "$(git-scope pick)"

Choose repositories, with any command that looks or acts:
  -g, --group NAME   Those of a group in the config file
  -f, --filter TEXT  Those that match, for example "is:dirty branch:feat/*"
                     Keys: is, branch, name, path, vcs. A leading - excludes.

Act on every repository found:
  fetch          git fetch --all --prune      | jj git fetch --all-remotes
  pull-rebase    git pull --rebase            | jj git fetch, then rebase on trunk()
  push           git push                     | jj git push
  switch         git switch <branch>          | jj new <bookmark>
  create-branch  git switch -c <branch>       | jj bookmark create <bookmark>
  merge-no-ff    git merge --no-ff <branch>   | jj new @ <bookmark>

  -n, --dry-run      Show what would run, without running it
  -y, --yes          Don't ask for confirmation (needed in scripts)
  -j, --jobs N       Repositories to process at once
  -i, --interactive  One at a time, so that git or ssh can ask for a password

Other:
  init           Create the config file interactively
  issue          Open the GitHub issues page
  help           Show this help

Examples:
  git-scope                             # Configured directories, or the current one
  git-scope ~/code ~/work               # Specific directories
  git-scope status                      # What needs attention?
  git-scope fetch --group payments
  git-scope push --filter "is:ahead -is:dirty"
  git-scope standup 3d --author "Jane Doe"
  git-scope standup 2w --current-branch
  git-scope switch main --dry-run
  git-scope pull-rebase --yes ~/code
`

func usage(w io.Writer) {
	_, _ = fmt.Fprintf(w, usageText, app.Version)
}

func main() {
	var sel selection
	flag.Func("config", "", nonEmpty(&sel.configPath))
	sel.addFlags(flag.CommandLine)
	var showVersion bool
	flag.BoolVar(&showVersion, "v", false, "Show version")
	flag.BoolVar(&showVersion, "version", false, "Show version")
	flag.Usage = func() { usage(os.Stderr) }
	flag.Parse()

	if showVersion {
		fmt.Printf("git-scope v%s\n", app.Version)
		return
	}
	cmd, args := parseCommand(flag.Args())
	err := run(cmd, args, sel)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "git-scope:", err)
		os.Exit(1)
	}
}

// parseCommand splits the arguments into a command and its arguments. Anything
// that is not a command is taken as a directory for the dashboard.
func parseCommand(args []string) (cmd string, cmdArgs []string) {
	if len(args) == 0 {
		return "", nil
	}
	switch args[0] {
	case "tui", "pick", "status", "scan", "scan-all", "standup", "init", "issue", "help",
		string(vcs.Fetch), string(vcs.PullRebase), string(vcs.Push),
		string(vcs.Switch), string(vcs.CreateBranch), string(vcs.Merge):
		return args[0], args[1:]
	default:
		return "tui", args
	}
}

func run(cmd string, args []string, sel selection) error {
	switch cmd {
	case "help":
		usage(os.Stdout)
		return nil
	case "init":
		return runInit(os.Stdin, sel.configFile())
	case "issue":
		if err := browser.Open(issuesURL); err != nil {
			return fmt.Errorf("open browser: %w (visit %s)", err, issuesURL)
		}
		return nil
	case "scan-all":
		return runScanAll()
	case "tui", "":
		return runDashboard(args, sel)
	case "pick":
		return runPick(args, sel)
	case "status":
		return runStatus(args, sel)
	case "scan":
		return runScan(args, sel)
	case "standup":
		return runStandup(args, sel)
	default:
		return runBatch(vcs.Action(cmd), args, sel)
	}
}

func resolveDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("a directory argument is empty")
	}
	path := paths.Resolve(dir)
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%q is not a command or a directory (see git-scope help)", dir)
	}
	return path, nil
}

// newFlags returns a flag set for the options of one command.
func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.Usage = func() { usage(fs.Output()) }
	return fs
}

// parseMixed parses flags that may appear before, between or after the
// positional arguments, which it returns.
func parseMixed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}
