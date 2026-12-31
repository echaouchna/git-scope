// Package dirwalk walks directory trees quickly. It works in parallel, and it
// remembers what each directory contained, so that a directory is only listed
// again after it changed. Checking for a change is about ten times cheaper.
package dirwalk

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Dir is a directory found by Walk.
type Dir struct {
	Path    string
	Entries int  // number of files and directories in it
	HasRepo bool // it has a .git or .jj entry
}

// Walk calls visit for root and every directory below it, from several
// goroutines and in no particular order. skip decides which subdirectories are
// left out, apart from .git and .jj, which always are; root itself is always
// visited. Symlinks are not followed, and unreadable directories are skipped.
func Walk(root string, skip func(path string) bool, visit func(Dir)) {
	w := walker{skip: skip, visit: visit, slots: make(chan struct{}, workers()-1)}
	w.walk(root)
	w.wg.Wait()
}

// workers is low because parallel listing makes macOS spend its time waiting
// for locks: 4 was the fastest there, and 32 slower than 3.
func workers() int {
	if runtime.GOOS == "darwin" {
		return 4
	}
	return max(4, min(16, runtime.NumCPU()))
}

type walker struct {
	skip  func(path string) bool
	visit func(Dir)
	slots chan struct{}
	wg    sync.WaitGroup
}

func (w *walker) walk(path string) {
	n, ok := known.list(path)
	if !ok {
		return
	}
	w.visit(Dir{Path: path, Entries: n.entries, HasRepo: n.hasRepo})
	for _, name := range n.dirs {
		child := join(path, name)
		if w.skip(child) {
			continue
		}
		select {
		case w.slots <- struct{}{}:
			w.wg.Go(func() {
				defer func() { <-w.slots }()
				w.walk(child)
			})
		default:
			w.walk(child)
		}
	}
}

// join is filepath.Join for a clean directory and a plain name.
func join(dir, name string) string {
	if os.IsPathSeparator(dir[len(dir)-1]) {
		return dir + name
	}
	return dir + string(filepath.Separator) + name
}

// stamp changes whenever entries are added to, removed from or renamed in a
// directory. Unlike the modification time, tools such as rsync can't set the
// change time back.
type stamp struct {
	inode uint64
	ctime int64 // nanoseconds
}

// node is what is known about a directory.
type node struct {
	stamp   stamp
	entries int
	hasRepo bool
	dirs    []string // names of its subdirectories, except .git and .jj
}

// index holds the directories seen so far, in this run or an earlier one.
type index struct {
	mu    sync.RWMutex
	nodes map[string]node
	dirty bool // something is not in the index file yet
}

var known = &index{nodes: map[string]node{}}

// settled is how old a change must be to trust the stamp. Some file systems
// have coarse timestamps, so a second change could go unnoticed before that.
const settled = 2 * time.Second

func (x *index) list(path string) (node, bool) {
	before, stamped := readStamp(path)
	if stamped {
		x.mu.RLock()
		n, ok := x.nodes[path]
		x.mu.RUnlock()
		if ok && n.stamp == before {
			return n, true
		}
	}
	n, ok := readNode(path)
	if !ok {
		return node{}, false
	}
	if stamped && time.Since(time.Unix(0, before.ctime)) > settled {
		n.stamp = before
		x.mu.Lock()
		x.nodes[path] = n
		x.dirty = true
		x.mu.Unlock()
	}
	return n, true
}

func readNode(path string) (node, bool) {
	f, err := os.Open(path)
	if err != nil {
		return node{}, false
	}
	defer func() { _ = f.Close() }()
	entries, err := f.ReadDir(-1)
	if err != nil && len(entries) == 0 {
		return node{}, false
	}
	n := node{entries: len(entries)}
	for _, entry := range entries {
		// .git is a file in linked worktrees and submodules.
		if name := entry.Name(); name == ".git" || name == ".jj" {
			n.hasRepo = true
		} else if entry.IsDir() {
			n.dirs = append(n.dirs, name)
		}
	}
	return n, true
}
