package cache

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/scan"
)

func TestSaveAndLoad(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "nested")
	store := NewStore(filepath.Join(dir, "repos.json"))
	opts := scan.Options{Roots: []string{"/a"}, Ignore: []string{"x"}}

	if _, err := store.Load(opts); !os.IsNotExist(err) {
		t.Fatalf("missing cache: %v", err)
	}
	want := model.Repo{Name: "r", Path: "/a/r", VCS: model.JJ}
	if err := store.Save([]model.Repo{want}, opts); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(opts)
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	for _, other := range []scan.Options{
		{Roots: []string{"/b"}, Ignore: opts.Ignore},
		{Roots: opts.Roots},
		{Roots: opts.Roots, Ignore: opts.Ignore, IncludeSubmodules: true},
	} {
		if _, err := store.Load(other); !errors.Is(err, ErrMismatch) {
			t.Errorf("Load(%+v) = %v, want ErrMismatch", other, err)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("temporary files left behind: %v", entries)
	}
}
