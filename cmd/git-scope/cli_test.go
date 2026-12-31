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

	opts, dirs, err := parseStandupArgs(nil)
	if err != nil || opts.Since != "24h" || !opts.AllBranches || len(dirs) != 0 {
		t.Fatalf("defaults: %+v %v %v", opts, dirs, err)
	}
	opts, dirs, err = parseStandupArgs([]string{"3d", "--current-branch", dir, "--author", "Jane Doe"})
	if err != nil || opts.Since != "3d" || opts.AllBranches || opts.Author != "Jane Doe" || len(dirs) != 1 {
		t.Fatalf("mixed: %+v %v %v", opts, dirs, err)
	}
	opts, dirs, err = parseStandupArgs([]string{dir})
	if err != nil || opts.Since != "24h" || len(dirs) != 1 {
		t.Fatalf("directory only: %+v %v %v", opts, dirs, err)
	}
}

func TestParseBatchArgs(t *testing.T) {
	t.Parallel()
	b, err := parseBatchArgs(vcs.Switch, []string{"main", "--dry-run", "-j", "3", "/dir"})
	if err != nil || b.Branch != "main" || !b.dryRun || b.yes || b.Workers != 3 || len(b.dirs) != 1 {
		t.Fatalf("got %+v, %v", b, err)
	}
	if b, err := parseBatchArgs(vcs.Fetch, []string{"/dir", "-y"}); err != nil || !b.yes || len(b.dirs) != 1 {
		t.Fatalf("got %+v, %v", b, err)
	}
	if _, err := parseBatchArgs(vcs.Switch, nil); err == nil {
		t.Fatal("switch without a branch should fail")
	}
}

func TestLoadConfigRejectsUnknownDirectory(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.yml")
	if _, err := loadConfig(path, []string{"stauts"}); err == nil || !strings.Contains(err.Error(), "stauts") {
		t.Fatalf("a mistyped command should be reported, got %v", err)
	}
	if _, err := loadConfig(path, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("reading must not create a config file")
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
	if err := printPlan(&out, repos, opts); err != nil || strings.Count(out.String(), "git switch topic") != 2 {
		t.Fatalf("plan: %v\n%s", err, out.String())
	}
	out.Reset()
	err := executeBatch(context.Background(), &out, repos, opts)
	if err == nil || !strings.Contains(out.String(), "1 ok, 1 failed, 0 not run") {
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
