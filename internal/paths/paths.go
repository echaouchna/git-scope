// Package paths is the one place that decides how paths are expanded,
// where git-scope keeps its files, and how those files are replaced.
package paths

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Expand replaces a leading ~ and makes the path absolute.
func Expand(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~"+string(filepath.Separator)) {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[1:])
		}
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return path
}

// Resolve is Expand with symlinks resolved, so that two paths to the same
// directory are equal. A path that doesn't exist is only expanded.
func Resolve(path string) string {
	path = Expand(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// ConfigFile returns the config file's default path. $XDG_CONFIG_HOME is
// honored, unless only ~/.config, which older versions always used, has a file.
func ConfigFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "./config.yml"
	}
	legacy := filepath.Join(home, ".config", "git-scope", "config.yml")
	base := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) {
		return legacy
	}
	path := filepath.Join(base, "git-scope", "config.yml")
	if !exists(path) && exists(legacy) {
		return legacy
	}
	return path
}

// CacheDir returns the directory for cache, log and state files.
func CacheDir() (string, error) {
	if base := os.Getenv("XDG_CACHE_HOME"); filepath.IsAbs(base) {
		return filepath.Join(base, "git-scope"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "git-scope"), nil
}

// WriteFile replaces a file in one step, so that a crash or a second instance
// never leaves half of it. An existing file keeps its permissions, and a
// symlink keeps pointing to the file it did.
func WriteFile(path string, data []byte) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	} else if target, err := os.Readlink(path); err == nil {
		// The symlink's target doesn't exist yet.
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
