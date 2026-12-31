package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
