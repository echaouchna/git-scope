package config

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/echaouchna/git-scope/internal/paths"
)

// GroupNames lists the configured groups.
func (c *Config) GroupNames() []string {
	return slices.Sorted(maps.Keys(c.Groups))
}

// GroupRoots returns the directories of a group. Patterns are expanded each
// time, so new directories are included. A path that doesn't exist is an error:
// a batch command must not silently leave a repository out.
func (c *Config) GroupRoots(name string) ([]string, error) {
	entries, ok := c.Groups[name]
	if !ok {
		if len(c.Groups) == 0 {
			return nil, fmt.Errorf("unknown group %q; %s has no groups", name, c.ConfigPath)
		}
		return nil, fmt.Errorf("unknown group %q; there are %s", name, strings.Join(c.GroupNames(), ", "))
	}
	var roots []string
	for _, entry := range entries {
		matches, err := expandEntry(entry)
		if err != nil {
			return nil, fmt.Errorf("group %s: %w", name, err)
		}
		roots = append(roots, matches...)
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("group %s is empty", name)
	}
	return roots, nil
}

func expandEntry(entry string) ([]string, error) {
	entry, err := expandVariables(entry)
	if err != nil {
		return nil, err
	}
	path := paths.Expand(entry)
	if isDir(path) {
		return []string{paths.Resolve(path)}, nil
	}
	matches, err := filepath.Glob(path)
	if err != nil {
		return nil, fmt.Errorf("invalid pattern %q: %w", entry, err)
	}
	var dirs []string
	for _, match := range matches {
		if isDir(match) {
			dirs = append(dirs, paths.Resolve(match))
		}
	}
	if len(dirs) == 0 {
		return nil, fmt.Errorf("there is no directory %s", entry)
	}
	return dirs, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// expandVariables replaces $NAME and ${NAME}. A missing variable is an error,
// because what is left of the path is another directory, often the current one.
func expandVariables(path string) (string, error) {
	missing := ""
	expanded := os.Expand(path, func(name string) string {
		value := os.Getenv(name)
		if value == "" && missing == "" {
			missing = name
		}
		return value
	})
	switch {
	case missing != "":
		return "", fmt.Errorf("%q uses $%s, which is not set", path, missing)
	case strings.TrimSpace(expanded) == "":
		return "", fmt.Errorf("a path is empty")
	}
	return expanded, nil
}
