package dirwalk

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/echaouchna/git-scope/internal/paths"
)

const (
	// magic changes whenever older index files must not be reused.
	magic = "git-scope dirs 1\n"
	// maxStored keeps the index of a whole home directory from being written
	// and read each time.
	maxStored = 200_000
)

var errCorrupt = errors.New("corrupt directory index")

func indexFile(root string) (string, error) {
	dir, err := paths.CacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(dir, "dirs", hex.EncodeToString(sum[:8])), nil
}

// Load reads what earlier runs learned about root. Nothing depends on it
// except speed, and every directory is still checked for changes.
func Load(root string) {
	path, err := indexFile(root)
	if err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	nodes, err := decode(root, data)
	if err != nil {
		return
	}
	known.mu.Lock()
	defer known.mu.Unlock()
	for path, n := range nodes {
		if _, ok := known.nodes[path]; !ok {
			known.nodes[path] = n
		}
	}
}

// Save stores what is known about the given roots for later runs, if anything
// changed.
func Save(roots ...string) error {
	known.mu.Lock()
	dirty := known.dirty
	known.dirty = false
	known.mu.Unlock()
	if !dirty {
		return nil
	}
	var errs []error
	for _, root := range roots {
		path, err := indexFile(root)
		if err != nil {
			return err
		}
		known.mu.RLock()
		data, ok := encode(root, known.nodes)
		known.mu.RUnlock()
		if ok {
			errs = append(errs, paths.WriteFile(path, data))
		}
	}
	return errors.Join(errs...)
}

// encode writes the tree depth first, so that no path is written in full.
func encode(root string, nodes map[string]node) ([]byte, bool) {
	out := []byte(magic)
	out = binary.AppendUvarint(out, uint64(len(root)))
	out = append(out, root...)
	count := 0
	var write func(path string)
	write = func(path string) {
		n, ok := nodes[path]
		if !ok {
			out = append(out, 0) // skipped or changing
			return
		}
		count++
		kind := byte(1)
		if n.hasRepo {
			kind = 2
		}
		out = append(out, kind)
		out = binary.AppendUvarint(out, n.stamp.inode)
		out = binary.AppendVarint(out, n.stamp.ctime)
		out = binary.AppendUvarint(out, uint64(n.entries))
		out = binary.AppendUvarint(out, uint64(len(n.dirs)))
		for _, name := range n.dirs {
			out = binary.AppendUvarint(out, uint64(len(name)))
			out = append(out, name...)
			write(join(path, name))
		}
	}
	write(root)
	return out, count > 0 && count <= maxStored
}

type decoder struct {
	data  []byte
	nodes map[string]node
	err   error
}

func decode(root string, data []byte) (map[string]node, error) {
	data, ok := bytes.CutPrefix(data, []byte(magic))
	if !ok {
		return nil, errCorrupt
	}
	d := decoder{data: data, nodes: make(map[string]node, len(data)/32)}
	if d.text() != root { // another root with the same hash
		return nil, errCorrupt
	}
	d.node(root)
	if d.err == nil && len(d.data) > 0 {
		d.err = errCorrupt
	}
	return d.nodes, d.err
}

func (d *decoder) node(path string) {
	if d.err != nil || len(d.data) == 0 {
		d.err = errCorrupt
		return
	}
	kind := d.data[0]
	d.data = d.data[1:]
	if kind == 0 {
		return
	}
	n := node{hasRepo: kind == 2}
	n.stamp.inode = d.uvarint()
	ctime, size := binary.Varint(d.data)
	if size <= 0 {
		d.err = errCorrupt
		return
	}
	n.stamp.ctime, d.data = ctime, d.data[size:]
	n.entries = int(d.uvarint())
	count := d.uvarint()
	if count > uint64(len(d.data)) {
		d.err = errCorrupt
		return
	}
	for range count {
		name := d.text()
		if d.err != nil || name == "" {
			d.err = errCorrupt
			return
		}
		n.dirs = append(n.dirs, name)
		d.node(join(path, name))
	}
	d.nodes[path] = n
}

func (d *decoder) uvarint() uint64 {
	v, size := binary.Uvarint(d.data)
	if size <= 0 {
		d.err = errCorrupt
		d.data = nil
		return 0
	}
	d.data = d.data[size:]
	return v
}

func (d *decoder) text() string {
	size := d.uvarint()
	if size > uint64(len(d.data)) {
		d.err = errCorrupt
		return ""
	}
	s := string(d.data[:size])
	d.data = d.data[size:]
	return s
}

// Forget drops what is known about all directories, but not what is
// saved on disk. It is for measuring how long a first scan takes.
func Forget() {
	known.mu.Lock()
	defer known.mu.Unlock()
	clear(known.nodes)
	known.dirty = false
}
