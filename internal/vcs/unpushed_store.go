package vcs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/echaouchna/git-scope/internal/paths"
)

// unpushedFormat changes whenever older files must not be reused.
const unpushedFormat = 2

// unpushedChanged means that there are answers that are not on disk yet.
var unpushedChanged atomic.Bool

type unpushedFile struct {
	Version int                       `json:"version"`
	Repos   map[string]unpushedResult `json:"repos"`
}

func unpushedPath() (string, error) {
	dir, err := paths.CacheDir()
	return filepath.Join(dir, "unpushed.json"), err
}

// LoadUnpushed reads the answers of earlier runs. They are only used for
// repositories whose branches are still the same.
func LoadUnpushed() {
	path, err := unpushedPath()
	if err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var file unpushedFile
	if json.Unmarshal(data, &file) != nil || file.Version != unpushedFormat {
		return
	}
	for dir, result := range file.Repos {
		unpushedCache.LoadOrStore(dir, result)
	}
}

// SaveUnpushed stores the answers for later runs, if there are new ones. It
// only makes them faster, so errors don't matter.
func SaveUnpushed() {
	if !unpushedChanged.Swap(false) {
		return
	}
	file := unpushedFile{Version: unpushedFormat, Repos: map[string]unpushedResult{}}
	unpushedCache.Range(func(key, value any) bool {
		if _, ok := GitDir(key.(string)); ok { // else it was deleted
			file.Repos[key.(string)] = value.(unpushedResult)
		}
		return true
	})
	path, err := unpushedPath()
	if err != nil {
		return
	}
	if data, err := json.Marshal(file); err == nil {
		_ = paths.WriteFile(path, data)
	}
}
