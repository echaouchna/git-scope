package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/echaouchna/git-scope/internal/paths"
)

// NormalizeWorkspacePath normalizes a workspace path input from the user.
// It expands ~, converts relative paths to absolute, resolves symlinks,
// and validates that the path exists and is a directory.
func NormalizeWorkspacePath(input string) (string, error) {
	if input == "" {
		return "", fmt.Errorf("path cannot be empty")
	}

	path := paths.Expand(input)

	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("path does not exist: %s", input)
		}
		return "", fmt.Errorf("cannot access path: %w", err)
	}

	if !info.IsDir() {
		return "", fmt.Errorf("path is not a directory: %s", input)
	}

	return paths.Resolve(path), nil
}

// CompleteDirectoryPath attempts to complete a partial directory path.
// It returns the completed path if a unique match is found, or the longest
// common prefix if multiple matches exist. Returns the original input if
// no matches are found.
func CompleteDirectoryPath(input string) string {
	if input == "" {
		return input
	}

	hadTilde := strings.HasPrefix(input, "~")
	path := paths.Expand(input)
	if done := completeExistingDir(path, hadTilde); done != "" {
		return done
	}

	dir := filepath.Dir(path)
	prefix := filepath.Base(path)
	matches, ok := matchingDirectories(dir, prefix)
	if !ok || len(matches) == 0 {
		return input
	}
	if len(matches) == 1 {
		return formatCompletionPath(filepath.Join(dir, matches[0]), hadTilde, true)
	}

	commonPrefix := longestCommonPrefix(matches)
	if len(commonPrefix) <= len(prefix) {
		return input
	}
	return formatCompletionPath(filepath.Join(dir, commonPrefix), hadTilde, false)
}

func completeExistingDir(path string, hadTilde bool) string {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return ""
	}
	return formatCompletionPath(path, hadTilde, true)
}

func matchingDirectories(dir, prefix string) ([]string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}

	matches := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
			matches = append(matches, entry.Name())
		}
	}
	return matches, true
}

func longestCommonPrefix(values []string) string {
	if len(values) == 0 {
		return ""
	}
	prefix := values[0]
	for _, value := range values[1:] {
		for i := 0; i < len(prefix) && i < len(value); i++ {
			if prefix[i] != value[i] {
				prefix = prefix[:i]
				break
			}
		}
		if len(value) < len(prefix) {
			prefix = value
		}
	}
	return prefix
}

func formatCompletionPath(path string, hadTilde, withTrailingSlash bool) string {
	formatted := path
	if hadTilde {
		home, err := os.UserHomeDir()
		if err == nil && strings.HasPrefix(path, home) {
			formatted = "~" + strings.TrimPrefix(path, home)
		}
	}
	if withTrailingSlash && !strings.HasSuffix(formatted, "/") {
		formatted += "/"
	}
	return formatted
}
