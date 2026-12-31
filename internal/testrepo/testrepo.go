// Package testrepo creates throwaway git and jj repositories for tests.
package testrepo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Setup isolates git and jj from the user's configuration.
func Setup(t *testing.T) {
	t.Helper()
	env, err := isolatedEnv(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range env {
		t.Setenv(key, value)
	}
}

// Main is Setup for a whole package, so that its tests can run in parallel.
// Call it from TestMain.
func Main(m *testing.M) {
	dir, err := os.MkdirTemp("", "testrepo")
	if err != nil {
		panic(err)
	}
	env, err := isolatedEnv(dir)
	if err != nil {
		panic(err)
	}
	for key, value := range env {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func isolatedEnv(dir string) (map[string]string, error) {
	jjConfig, gitConfig := filepath.Join(dir, "jj.toml"), filepath.Join(dir, "gitconfig")
	err := errors.Join(
		os.WriteFile(jjConfig, []byte("user.name = \"Test User\"\nuser.email = \"test@example.com\"\n"), 0o644),
		os.WriteFile(gitConfig, []byte("[user]\nname = Test User\nemail = test@example.com\n[init]\ndefaultBranch = main\n[protocol \"file\"]\nallow = always\n"), 0o644),
	)
	return map[string]string{
		// git-scope's own files, and what git and jj keep per user.
		"HOME":                dir,
		"USERPROFILE":         dir,
		"XDG_CONFIG_HOME":     filepath.Join(dir, "config"),
		"XDG_CACHE_HOME":      filepath.Join(dir, "cache"),
		"XDG_STATE_HOME":      filepath.Join(dir, "state"),
		"XDG_DATA_HOME":       filepath.Join(dir, "data"),
		"APPDATA":             filepath.Join(dir, "config"),
		"LOCALAPPDATA":        filepath.Join(dir, "cache"),
		"JJ_CONFIG":           jjConfig,
		"GIT_CONFIG_GLOBAL":   gitConfig,
		"GIT_CONFIG_NOSYSTEM": "1",
	}, err
}

// RequireJJ skips the test if jj is not installed.
func RequireJJ(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj is not installed")
	}
}

// Dir returns a temporary directory without symlinks in its path.
func Dir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// Try runs a command in dir and returns its combined output.
func Try(dir string, argv ...string) (string, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Run is Try, but fails the test on error.
func Run(t *testing.T, dir string, argv ...string) string {
	t.Helper()
	out, err := Try(dir, argv...)
	if err != nil {
		t.Fatalf("%v failed: %v\n%s", argv, err, out)
	}
	return out
}

// Write creates a file and its parent directories.
func Write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Commit writes a file and commits it with git.
func Commit(t *testing.T, dir, file, content, message string) {
	t.Helper()
	Write(t, filepath.Join(dir, file), content)
	Run(t, dir, "git", "add", ".")
	Run(t, dir, "git", "commit", "-qm", message)
}

// Git creates a git repository with one commit.
func Git(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	Run(t, dir, "git", "init", "-q")
	Commit(t, dir, "file", "one\n", "first commit")
}

// JJ creates a jj repository with one commit bookmarked as main.
func JJ(t *testing.T, dir string, colocate bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mode := "--no-colocate"
	if colocate {
		mode = "--colocate"
	}
	Run(t, dir, "jj", "git", "init", mode)
	Write(t, filepath.Join(dir, "file"), "one\n")
	Run(t, dir, "jj", "commit", "-m", "first commit")
	Run(t, dir, "jj", "bookmark", "create", "main", "-r", "@-")
}
