// Package cache stores the last scan so the dashboard can open instantly.
package cache

import (
	"encoding/json"
	"errors"
	"os"
	"slices"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/paths"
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

// Save replaces the cache.
func (s *Store) Save(repos []model.Repo, opts scan.Options) error {
	data, err := json.Marshal(contents{Version: formatVersion, Options: opts, Repos: repos})
	if err != nil {
		return err
	}
	return paths.WriteFile(s.path, data)
}

func sameOptions(a, b scan.Options) bool {
	return slices.Equal(a.Roots, b.Roots) &&
		slices.Equal(a.Ignore, b.Ignore) &&
		a.IncludeSubmodules == b.IncludeSubmodules
}
