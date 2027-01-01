package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/echaouchna/git-scope/internal/config"
	"github.com/echaouchna/git-scope/internal/filter"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/paths"
	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/tui"
)

// selection is what the options say about which repositories to use.
type selection struct {
	configPath string // empty unless -config was given
	group      string
	filter     string
}

func (s *selection) addFlags(fs *flag.FlagSet) {
	for _, name := range []string{"g", "group"} {
		fs.Func(name, "", nonEmpty(&s.group))
	}
	for _, name := range []string{"f", "filter"} {
		fs.Func(name, "", nonEmpty(&s.filter))
	}
}

// nonEmpty rejects empty values. They usually come from a shell variable that
// is not set, and ignoring them would act on more repositories than intended.
func nonEmpty(target *string) func(string) error {
	return func(value string) error {
		if strings.TrimSpace(value) == "" {
			return errors.New("it must not be empty")
		}
		*target = value
		return nil
	}
}

func (s *selection) configFile() string {
	if s.configPath != "" {
		return s.configPath
	}
	return paths.ConfigFile()
}

// load reads the config and replaces its roots with dirs or the group, if any.
func (s *selection) load(dirs []string) (*config.Config, error) {
	cfg, err := s.loadFile()
	if err != nil {
		return nil, err
	}
	if s.group != "" {
		if len(dirs) > 0 {
			return nil, errors.New("use either --group or directories, not both")
		}
		cfg.Roots, err = cfg.GroupRoots(s.group)
		return cfg, err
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

func (s *selection) loadFile() (*config.Config, error) {
	if s.configPath != "" {
		// Falling back to the current directory would hide a mistyped path.
		if _, err := os.Stat(s.configPath); errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("there is no config file %s; create it with: git-scope -config %s init", s.configPath, s.configPath)
		}
	}
	cfg, err := config.Load(s.configFile())
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}
	return cfg, nil
}

// repos scans and applies the filter. Roots that can't be scanned are only a
// warning.
func (s *selection) repos(dirs []string) ([]model.Repo, error) {
	repos, bad, err := s.scan(dirs)
	if len(bad) > 0 {
		fmt.Fprintf(os.Stderr, "git-scope: warning: the list is incomplete, can't read %s\n", strings.Join(bad, ", "))
	}
	return repos, err
}

// reposToChange is repos for commands that act on them. A missing root is an
// error, or the command would seem to have worked everywhere.
func (s *selection) reposToChange(dirs []string) ([]model.Repo, error) {
	repos, bad, err := s.scan(dirs)
	if len(bad) > 0 {
		return nil, fmt.Errorf("nothing was run, because these directories can't be read: %s", strings.Join(bad, ", "))
	}
	return repos, err
}

func (s *selection) scan(dirs []string) (repos []model.Repo, unreadable []string, err error) {
	var matches filter.Filter
	if s.filter != "" {
		if matches, err = filter.ParseStrict(s.filter); err != nil {
			return nil, nil, err
		}
	}
	cfg, err := s.load(dirs)
	if err != nil {
		return nil, nil, err
	}
	return matches.Apply(scan.Repos(cfg.ScanOptions())), scan.UnreadableRoots(cfg.Roots), nil
}

func runScan(args []string, sel selection) error {
	flags := newFlags("scan")
	sel.addFlags(flags)
	dirs, err := parseMixed(flags, args)
	if err != nil {
		return err
	}
	repos, err := sel.repos(dirs)
	if err != nil {
		return err
	}
	return scan.PrintJSON(os.Stdout, repos)
}

func runDashboard(args []string, sel selection) error {
	cfg, err := sel.loadForDashboard("tui", args)
	if err != nil {
		return err
	}
	return tui.Run(cfg, tui.Options{Group: sel.group, Search: sel.filter})
}

func runPick(args []string, sel selection) error {
	cfg, err := sel.loadForDashboard("pick", args)
	if err != nil {
		return err
	}
	path, err := tui.Pick(cfg, tui.Options{Group: sel.group, Search: sel.filter})
	if err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}

func (s *selection) loadForDashboard(cmd string, args []string) (*config.Config, error) {
	flags := newFlags(cmd)
	s.addFlags(flags)
	dirs, err := parseMixed(flags, args)
	if err != nil {
		return nil, err
	}
	if _, err := filter.ParseStrict(s.filter); err != nil {
		return nil, err
	}
	// Only the dashboard writes a starter config; other commands just read.
	if s.configPath == "" && cmd == "tui" {
		if _, err := config.EnsureConfigFile(s.configFile()); err != nil {
			fmt.Fprintln(os.Stderr, "git-scope: warning:", err)
		}
	}
	if cfg, err := s.load(dirs); err != nil || s.group == "" {
		return cfg, err
	}
	// The dashboard can leave the group, so it needs the configured roots too.
	return s.loadFile()
}
