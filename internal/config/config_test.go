package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/testrepo"
)

func TestLoadMissingFileUsesDefaultsWithoutCreatingIt(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "git-scope", "config.yml")
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if len(cfg.Roots) == 0 || cfg.Editor == "" || len(cfg.Ignore) == 0 {
		t.Fatalf("expected defaults, got %+v", cfg)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("Load must not create the config file, stat err=%v", err)
	}
}

func TestEnsureConfigFileCreatesLoadableTemplate(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "git-scope", "config.yml")
	if created, err := EnsureConfigFile(cfgPath); err != nil || !created {
		t.Fatalf("EnsureConfigFile = %v, %v", created, err)
	}
	if _, err := Load(cfgPath); err != nil {
		t.Fatalf("template does not load: %v", err)
	}
	if created, err := EnsureConfigFile(cfgPath); err != nil || created {
		t.Fatalf("second EnsureConfigFile = %v, %v", created, err)
	}
}

func TestSaveBookmarksKeepsTheRestOfTheFile(t *testing.T) {
	t.Parallel()

	cfgPath := filepath.Join(t.TempDir(), "config.yml")
	original := "# my notes\nroots:\n  - ~/code # work\neditor: nvim\n"
	if err := os.WriteFile(cfgPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	// Roots given on the command line must not leak into the file.
	cfg.Roots = []string{"/somewhere/else"}
	if err := cfg.SaveBookmarks([]string{"/repos/a", "/repos/b"}); err != nil {
		t.Fatalf("SaveBookmarks: %v", err)
	}

	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# my notes", "- ~/code # work", "editor: nvim", "- /repos/a"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("saved config lost %q:\n%s", want, data)
		}
	}
	reloaded, err := Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Bookmarks) != 2 {
		t.Fatalf("bookmarks = %v", reloaded.Bookmarks)
	}

	if err := reloaded.SaveBookmarks(nil); err != nil {
		t.Fatal(err)
	}
	if data, _ = os.ReadFile(cfgPath); string(data) != original {
		t.Fatalf("removing all bookmarks should restore the file, got:\n%s", data)
	}
}

// A bookmark must match its repository however either path was written.
func TestBookmarksMatchReposThroughSymlinks(t *testing.T) {
	testrepo.Setup(t)
	dir := testrepo.Dir(t)
	repo := filepath.Join(dir, "real", "code", "repo")
	testrepo.Git(t, repo)
	if err := os.Symlink(filepath.Join(dir, "real"), filepath.Join(dir, "link")); err != nil {
		t.Skip("cannot create symlinks:", err)
	}
	path := filepath.Join(dir, "config.yml")
	for _, names := range [][2]string{{"link", "real"}, {"real", "link"}, {"link", "link"}} {
		root := filepath.ToSlash(filepath.Join(dir, names[0], "code"))
		bookmark := filepath.ToSlash(filepath.Join(dir, names[1], "code", "repo"))
		testrepo.Write(t, path, "roots: ['"+root+"']\nbookmarks: ['"+bookmark+"']\n")
		cfg, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		repos := scan.Repos(cfg.ScanOptions())
		if len(repos) != 1 || cfg.Bookmarks[0] != repos[0].Path || repos[0].Path != repo {
			t.Errorf("root via %s, bookmark via %s: %v does not match %+v", names[0], names[1], cfg.Bookmarks, repos)
		}
	}
}
