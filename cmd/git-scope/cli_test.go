package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/echaouchna/git-scope/internal/config"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/paths"
	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/testrepo"
	"github.com/echaouchna/git-scope/internal/vcs"
)

func TestParseStandupArgs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	opts, err := parseStandupArgs(nil, &selection{})
	if err != nil || opts.Since != "24h" || !opts.AllBranches || len(opts.dirs) != 0 {
		t.Fatalf("defaults: %+v %v %v", opts, opts.dirs, err)
	}
	opts, err = parseStandupArgs([]string{"3d", "--current-branch", dir, "--author", "Jane Doe"}, &selection{})
	if err != nil || opts.Since != "3d" || opts.AllBranches || opts.Author != "Jane Doe" || len(opts.dirs) != 1 {
		t.Fatalf("mixed: %+v %v %v", opts, opts.dirs, err)
	}
	opts, err = parseStandupArgs([]string{dir}, &selection{})
	if err != nil || opts.Since != "24h" || len(opts.dirs) != 1 {
		t.Fatalf("directory only: %+v %v %v", opts, opts.dirs, err)
	}
}

func TestParseBatchArgs(t *testing.T) {
	t.Parallel()
	b, err := parseBatchArgs(vcs.Switch, []string{"main", "--dry-run", "-j", "3", "/dir"}, &selection{})
	if err != nil || b.Branch != "main" || !b.dryRun || b.yes || b.Workers != 3 || len(b.dirs) != 1 {
		t.Fatalf("got %+v, %v", b, err)
	}
	if b, err := parseBatchArgs(vcs.Fetch, []string{"/dir", "-y"}, &selection{}); err != nil || !b.yes || len(b.dirs) != 1 {
		t.Fatalf("got %+v, %v", b, err)
	}
	if _, err := parseBatchArgs(vcs.Switch, nil, &selection{}); err == nil {
		t.Fatal("switch without a branch should fail")
	}
}

func TestLoadRejectsWhatWouldChangeTheTargets(t *testing.T) {
	testrepo.Setup(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	load := func(config string, sel selection, dirs ...string) error {
		t.Helper()
		if config != "" {
			testrepo.Write(t, path, config)
		}
		_, err := sel.load(dirs)
		return err
	}
	if err := load("", selection{}); err != nil {
		t.Fatalf("no config file at the default path is fine, got %v", err)
	}
	if _, err := os.Stat(paths.ConfigFile()); !os.IsNotExist(err) {
		t.Fatal("reading must not create a config file")
	}
	groups := "groups:\n  one: ['" + filepath.ToSlash(dir) + "']\n"
	for want, err := range map[string]error{
		"stauts":                load("", selection{}, "stauts"), // a mistyped command
		"argument is empty":     load("", selection{}, ""),
		"no config file":        load("", selection{configPath: path}),
		"$GIT_SCOPE_UNSET":      load("roots: ['$GIT_SCOPE_UNSET/code']", selection{configPath: path}),
		"empty":                 load("roots: ['']", selection{configPath: path}),
		"unknown group":         load(groups, selection{configPath: path, group: "two"}),
		"either --group or dir": load(groups, selection{configPath: path, group: "one"}, dir),
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error with %q", err, want)
		}
	}
	if err := load(groups, selection{configPath: path, group: "one"}); err != nil {
		t.Error(err)
	}
	if _, err := parseBatchArgs(vcs.Push, []string{"--group", ""}, &selection{}); err == nil {
		t.Error("an empty group must not mean every repository")
	}
}

func TestConfirm(t *testing.T) {
	t.Parallel()
	for in, ok := range map[string]bool{"y\n": true, "YES\n": true, "n\n": false, "\n": false, "": false} {
		if err := confirm(strings.NewReader(in), &bytes.Buffer{}, 2); (err == nil) != ok {
			t.Errorf("confirm(%q) = %v", in, err)
		}
	}
}

func TestBatchAndStatusOutput(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "a"))
	testrepo.Git(t, filepath.Join(root, "b"))
	testrepo.Run(t, filepath.Join(root, "a"), "git", "branch", "topic")
	repos := scan.Repos(scan.Options{Roots: []string{root}})
	opts := vcs.BatchOptions{Action: vcs.Switch, Branch: "topic"}

	var out bytes.Buffer
	plan := vcs.Plan(repos, opts)
	printPlan(&out, plan)
	if got := out.String(); strings.Count(got, "git switch topic") != 1 || !strings.Contains(got, "SKIP: it has no branch topic") {
		t.Fatalf("plan:\n%s", got)
	}
	out.Reset()
	err := executeBatch(context.Background(), &out, plan, opts)
	if err == nil || !strings.Contains(out.String(), "1 ok, 0 failed, 1 skipped, 0 not run") {
		t.Fatalf("batch: %v\n%s", err, out.String())
	}

	out.Reset()
	testrepo.Write(t, filepath.Join(root, "b", "new"), "x")
	repos = scan.Repos(scan.Options{Roots: []string{root}})
	if err := printStatus(&out, repos, false); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "Dirty  b  main  ?1") || !strings.Contains(got, "1 of 2") || strings.Contains(got, "topic") {
		t.Fatalf("status:\n%s", got)
	}
	out.Reset()
	if err := printStatus(&out, []model.Repo{{Name: "x"}}, true); err != nil || !strings.Contains(out.String(), "Clean") {
		t.Fatalf("status --all: %v\n%s", err, out.String())
	}
}

func TestInitUsesTheGivenConfigPath(t *testing.T) {
	testrepo.Setup(t)
	path := filepath.Join(t.TempDir(), "custom.yml")
	for _, answers := range []string{"~/code\n\nnvim\n", "y\n~/code\n\nnvim\n"} { // create, then overwrite
		if err := runInit(strings.NewReader(answers), path); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(path)
		if err != nil || cfg.Editor != "nvim" || len(cfg.Roots) != 1 || filepath.Base(cfg.Roots[0]) != "code" {
			t.Fatalf("config = %+v, %v", cfg, err)
		}
	}
	if _, err := os.Stat(paths.ConfigFile()); !os.IsNotExist(err) {
		t.Fatal("init also wrote the default config file")
	}
}

func TestMissingRoots(t *testing.T) {
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(dir, "a"))
	path := filepath.Join(dir, "config.yml")
	testrepo.Write(t, path, "roots: ['"+filepath.ToSlash(dir)+"/a', '"+filepath.ToSlash(dir)+"/gone']\n")
	sel := selection{configPath: path}
	if repos, err := sel.repos(nil); err != nil || len(repos) != 1 {
		t.Errorf("a report should show the rest: %v, %v", repos, err)
	}
	if repos, err := sel.reposToChange(nil); err == nil || !strings.Contains(err.Error(), "gone") || repos != nil {
		t.Errorf("an action should not run on the rest: %v, %v", repos, err)
	}
	if _, err := (&selection{filter: "branch:"}).reposToChange([]string{dir}); err == nil {
		t.Error("a filter without a value must not select everything")
	}
}

func TestDashboardKeepsTheConfiguredRoots(t *testing.T) {
	testrepo.Setup(t)
	dir := filepath.ToSlash(testrepo.Dir(t))
	testrepo.Write(t, filepath.Join(dir, "work", "x"), "")
	path := filepath.Join(dir, "config.yml")
	testrepo.Write(t, path, "roots: ['"+dir+"']\ngroups: {work: ['"+dir+"/work'], typo: ['"+dir+"/wrok']}\n")
	cfg, err := (&selection{configPath: path, group: "work"}).loadForDashboard("tui", nil)
	if err != nil || filepath.ToSlash(cfg.Roots[0]) != dir {
		t.Errorf("roots = %+v, %v", cfg, err)
	}
	if _, err := (&selection{configPath: path, group: "typo"}).loadForDashboard("tui", nil); err == nil {
		t.Error("a broken group should be reported")
	}
}
