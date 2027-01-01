package vcs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// repoVariables point git at a repository regardless of the directory it runs
// in. They are set inside hooks and aliases, for example, and would send the
// command for every repository to the same one.
var repoVariables = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX", "GIT_CEILING_DIRECTORIES",
}

// Env returns the environment for commands that must act on the repository at
// dir and no other. Without it, git looks for a repository in the parent
// directories if the one at dir is broken.
func Env(dir string, extra ...string) []string {
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(repoVariables, strings.ToUpper(name))
	})
	// The variable holds a list, so a path with a separator can't be in it.
	// Actions are still safe in such a directory; see checkIdentity.
	if parent := filepath.Dir(dir); !strings.ContainsRune(parent, filepath.ListSeparator) {
		env = append(env, "GIT_CEILING_DIRECTORIES="+parent)
	}
	return append(env, extra...)
}
