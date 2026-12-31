package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/echaouchna/git-scope/internal/app"
	"github.com/echaouchna/git-scope/internal/browser"
	"github.com/echaouchna/git-scope/internal/config"
	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/tui"
	"github.com/echaouchna/git-scope/internal/vcs"
)

const issuesURL = "https://github.com/echaouchna/git-scope/issues"

const usageText = `git-scope v%s — See the status of all your git and jj repositories

Usage:
  git-scope [-config file] [command] [options] [directories...]

Look:
  (default)      Open the dashboard
  status         List repositories that need attention (--all for every one)
  scan           Print repositories as JSON
  scan-all       Scan your whole home directory and print a summary
  standup        Summarise recent work (default period: 24h, all branches)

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
  git-scope standup 3d --author "Jane Doe"
  git-scope standup 2w --current-branch
  git-scope switch main --dry-run
  git-scope pull-rebase --yes ~/code
`

func usage(w io.Writer) {
	_, _ = fmt.Fprintf(w, usageText, app.Version)
}

func main() {
	configPath := flag.String("config", config.DefaultConfigPath(), "Path to config file")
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
	err := run(cmd, args, *configPath)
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
	case "tui", "status", "scan", "scan-all", "standup", "init", "issue", "help",
		string(vcs.Fetch), string(vcs.PullRebase), string(vcs.Push),
		string(vcs.Switch), string(vcs.CreateBranch), string(vcs.Merge):
		return args[0], args[1:]
	default:
		return "tui", args
	}
}

func run(cmd string, args []string, configPath string) error {
	switch cmd {
	case "help":
		usage(os.Stdout)
		return nil
	case "init":
		runInit()
		return nil
	case "issue":
		if err := browser.Open(issuesURL); err != nil {
			return fmt.Errorf("open browser: %w (visit %s)", err, issuesURL)
		}
		return nil
	case "scan-all":
		return runScanAll()
	case "tui", "":
		return runDashboard(args, configPath)
	case "status":
		return runStatus(args, configPath)
	case "scan":
		cfg, err := loadConfig(configPath, args)
		if err != nil {
			return err
		}
		return scan.PrintJSON(os.Stdout, scan.Repos(cfg.ScanOptions()))
	case "standup":
		return runStandup(args, configPath)
	default:
		return runBatch(vcs.Action(cmd), args, configPath)
	}
}

func runDashboard(args []string, configPath string) error {
	// Only the dashboard writes a starter config; other commands just read.
	if _, err := config.EnsureConfigFile(configPath); err != nil {
		fmt.Fprintln(os.Stderr, "git-scope: warning:", err)
	}
	cfg, err := loadConfig(configPath, args)
	if err != nil {
		return err
	}
	return tui.Run(cfg)
}

// loadConfig reads the config and replaces its roots with dirs, if any.
func loadConfig(path string, dirs []string) (*config.Config, error) {
	cfg, err := config.Load(path)
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}
	if len(dirs) == 0 {
		return cfg, nil
	}
	cfg.Roots = make([]string, 0, len(dirs))
	for _, dir := range dirs {
		root, err := resolveDir(dir)
		if err != nil {
			return nil, err
		}
		cfg.Roots = append(cfg.Roots, root)
	}
	return cfg, nil
}

func resolveDir(dir string) (string, error) {
	path := dir
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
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
