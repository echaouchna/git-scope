package scan

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/testrepo"
)

func names(repos []model.Repo) []string {
	out := []string{}
	for _, r := range repos {
		out = append(out, r.Name)
	}
	slices.Sort(out)
	return out
}

func TestReposFindsEveryKind(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "plain"))
	testrepo.Git(t, filepath.Join(root, "node_modules", "ignored"))
	testrepo.Git(t, filepath.Join(root, "lib"))
	testrepo.Run(t, filepath.Join(root, "plain"), "git", "worktree", "add", "-q", "../linked")
	testrepo.Run(t, filepath.Join(root, "plain"), "git", "submodule", "--quiet", "add", filepath.Join(root, "lib"), "sub")

	opts := Options{Roots: []string{root, filepath.Join(root, "plain")}, Ignore: []string{"node_modules"}}
	if got := names(Repos(opts)); !slices.Equal(got, []string{"lib", "linked", "plain"}) {
		t.Fatalf("repos = %v", got)
	}
	opts.IncludeSubmodules = true
	if got := names(Repos(opts)); !slices.Contains(got, "sub") {
		t.Fatalf("submodule missing: %v", got)
	}
}

func TestReposFindsJJ(t *testing.T) {
	testrepo.RequireJJ(t)
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.JJ(t, filepath.Join(root, "colocated"), true)
	testrepo.JJ(t, filepath.Join(root, "separate"), false)
	repos := Repos(Options{Roots: []string{root}})
	if len(repos) != 2 {
		t.Fatalf("repos = %v", names(repos))
	}
	for _, r := range repos {
		if r.VCS != model.JJ || r.Status.ScanError != "" {
			t.Errorf("unexpected repo: %+v", r)
		}
	}
}

func TestRootIsNeverIgnoredAndMayBeASymlink(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	build := filepath.Join(root, "build")
	testrepo.Git(t, filepath.Join(build, "repo"))
	link := filepath.Join(root, "link")
	if err := os.Symlink(build, link); err != nil {
		t.Skip("symlinks are not available")
	}
	for _, r := range []string{build, link} {
		if got := names(Repos(Options{Roots: []string{r}, Ignore: []string{"build", "link"}})); !slices.Equal(got, []string{"repo"}) {
			t.Errorf("root %s: repos = %v", r, got)
		}
	}
}

func TestSystemDirsAreSkipped(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "code", "mine"))
	for _, dir := range []string{
		"Library", ".Trash", ".cache", ".local", ".cargo", ".rustup", ".npm", ".nvm",
		".vscode", ".idea", ".oh-my-zsh", ".ssh", "Google Drive", "Dropbox", "iCloud",
	} {
		// An empty .git is enough to be listed, as a broken repository.
		testrepo.Write(t, filepath.Join(root, dir, "sub", "theirs", ".git", "config"), "")
	}
	if got := names(Repos(Options{Roots: []string{root}})); !slices.Equal(got, []string{"mine"}) {
		t.Errorf("repos = %v", got)
	}
	// A root inside one of them was asked for.
	inside := filepath.Join(root, ".local", "sub")
	if got := names(Repos(Options{Roots: []string{inside}})); !slices.Equal(got, []string{"theirs"}) {
		t.Errorf("root in .local: repos = %v", got)
	}
}

func TestBrokenRepoReportsError(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Write(t, filepath.Join(root, "broken", ".git", "config"), "")
	repos := Repos(Options{Roots: []string{root}})
	if len(repos) != 1 || repos[0].Status.Severity() != model.SeverityError {
		t.Fatalf("repos = %+v", repos)
	}
	var out bytes.Buffer
	if err := PrintJSON(&out, repos); err != nil || !strings.Contains(out.String(), "scan_error") {
		t.Fatalf("json: %v\n%s", err, out.String())
	}
}
