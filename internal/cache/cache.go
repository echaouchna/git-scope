// Package cache stores the last scan so the dashboard can open instantly.
package cache

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/scan"
)

// formatVersion changes whenever older cache files must not be reused.
const formatVersion = 2

// ErrMismatch means the cache was written for other scan options.
var ErrMismatch = errors.New("cache does not match the scan options")

type contents struct {
	Version int          `json:"version"`
	Options scan.Options `json:"options"`
	Repos   []model.Repo `json:"repos"`
}

// Store is a cache file.
type Store struct {
	path string
}

// Dir returns the directory for git-scope's cache and log files.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "git-scope"), nil
}

// NewStore returns the store at path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Load returns the cached repositories if they were scanned with opts.
func (s *Store) Load(opts scan.Options) ([]model.Repo, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil, err
	}
	var c contents
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	if c.Version != formatVersion || !sameOptions(c.Options, opts) {
		return nil, ErrMismatch
	}
	return c.Repos, nil
}

// Save replaces the cache. It writes to a temporary file first so a crash or
// a second instance never leaves a truncated cache behind.
func (s *Store) Save(repos []model.Repo, opts scan.Options) error {
	data, err := json.Marshal(contents{Version: formatVersion, Options: opts, Repos: repos})
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "repos-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

func sameOptions(a, b scan.Options) bool {
	return slices.Equal(a.Roots, b.Roots) &&
		slices.Equal(a.Ignore, b.Ignore) &&
		a.IncludeSubmodules == b.IncludeSubmodules
}
