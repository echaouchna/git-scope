package dirwalk

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

func mkdir(t *testing.T, elem ...string) string {
	t.Helper()
	dir := filepath.Join(elem...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func skipSeven(path string) bool { return filepath.Base(path) == "7" }

// check compares Walk with filepath.WalkDir.
func check(t *testing.T, root string) {
	t.Helper()
	want := map[string]Dir{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if name := d.Name(); name == ".git" || name == ".jj" || skipSeven(path) {
			return filepath.SkipDir
		}
		entries, err := os.ReadDir(path)
		repo := slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == ".git" || e.Name() == ".jj" })
		want[path] = Dir{Path: path, Entries: len(entries), HasRepo: repo}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	got := map[string]Dir{}
	Walk(root, skipSeven, func(d Dir) {
		mu.Lock()
		defer mu.Unlock()
		if _, ok := got[d.Path]; ok {
			t.Errorf("%s was visited twice", d.Path)
		}
		got[d.Path] = d
	})
	if len(got) != len(want) {
		t.Errorf("visited %d directories, want %d", len(got), len(want))
	}
	for path, d := range want {
		if got[path] != d {
			t.Errorf("got %+v, want %+v", got[path], d)
		}
	}
}

func forget() { known = &index{nodes: map[string]node{}} }

func TestWalkStaysCorrectWhileTheTreeChanges(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	forget()
	root := t.TempDir()
	for i := range 40 {
		mkdir(t, root, fmt.Sprint(i%5), fmt.Sprint(i), "deep", "deeper")
	}
	mkdir(t, root, "1", "11", ".git", "objects")
	_ = os.Symlink(root, filepath.Join(root, "loop")) // must not be followed
	check(t, root)

	time.Sleep(settled + 100*time.Millisecond) // now the index is used
	check(t, root)
	if _, stamped := readStamp(root); stamped && len(known.nodes) == 0 {
		t.Fatal("nothing was remembered")
	}
	if err := Save(root); err != nil {
		t.Fatal(err)
	}

	changes := []func(){
		func() { mkdir(t, root, "2", "12", "deep", "new", "newer") },
		func() { mkdir(t, root, "3", "13", ".jj") },
		func() { _ = os.RemoveAll(filepath.Join(root, "4")) },
		func() { _ = os.Rename(filepath.Join(root, "0"), filepath.Join(root, "3", "moved")) },
		func() { _ = os.Rename(filepath.Join(root, "1", "16"), filepath.Join(root, "1", "7")) },
		func() { // a changed directory whose old modification time is put back
			dir := filepath.Join(root, "1", "21")
			info, err := os.Stat(dir)
			if err != nil {
				t.Fatal(err)
			}
			mkdir(t, dir, "sneaky")
			if err := os.Chtimes(dir, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		},
	}
	for _, change := range changes {
		change()
		check(t, root)
		forget() // as a new run would, starting from the saved index
		Load(root)
		check(t, root)
	}
	Walk(filepath.Join(root, "missing"), skipSeven, func(Dir) { t.Error("visited a missing root") })
}

func TestIndexFile(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "root")
	nodes := map[string]node{
		root:                          {stamp: stamp{1, 2}, entries: 5, dirs: []string{"a", "skipped"}},
		filepath.Join(root, "a"):      {stamp: stamp{1 << 60, 3}, entries: 1, hasRepo: true, dirs: []string{"b"}},
		filepath.Join(root, "a", "b"): {stamp: stamp{4, -5}},
	}
	data, ok := encode(root, nodes)
	if !ok {
		t.Fatal("nothing encoded")
	}
	got, err := decode(root, data)
	if err != nil || fmt.Sprint(got) != fmt.Sprint(nodes) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := decode("/other", data); err == nil {
		t.Error("an index of another root was accepted")
	}
	for i := range data { // must neither panic nor be accepted
		if _, err := decode(root, data[:i]); err == nil {
			t.Errorf("accepted an index cut off at %d of %d bytes", i, len(data))
		}
	}
}
