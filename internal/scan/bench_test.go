package scan

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/echaouchna/git-scope/internal/dirwalk"
)

func benchRepos(b *testing.B) Options {
	b.Helper()
	root := b.TempDir()
	b.Setenv("XDG_CACHE_HOME", b.TempDir())
	for i := range 40 {
		dir := filepath.Join(root, strconv.Itoa(i))
		for _, sub := range []string{"src/a", "src/b", "docs"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
				b.Fatal(err)
			}
		}
		if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
			b.Fatal(err, string(out))
		}
	}
	return Options{Roots: []string{root}}
}

// Cold: nothing is known about the directories.
func BenchmarkScanCold(b *testing.B) {
	opts := benchRepos(b)
	for b.Loop() {
		dirwalk.Forget()
		if err := os.RemoveAll(os.Getenv("XDG_CACHE_HOME")); err != nil {
			b.Fatal(err)
		}
		Repos(opts)
	}
}

func BenchmarkScanWarm(b *testing.B) {
	opts := benchRepos(b)
	Repos(opts)
	for b.Loop() {
		Repos(opts)
	}
}

func BenchmarkRefreshStatuses(b *testing.B) {
	repos := Repos(benchRepos(b))
	for b.Loop() {
		RefreshStatuses(repos)
	}
}
