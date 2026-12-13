package agentproject

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// file is one file of the tree to place; paths are slash-separated and relative to .fomo.
type file struct {
	data []byte
	exec bool
}

type tree map[string]file

// Record is placed.json: the release placed and the SHA-256 of every other file in the tree, so a later run can tell
// a whole tree from a damaged one without the package.
type Record struct {
	Package string            `json:"package"`
	Commit  string            `json:"commit"`
	Files   map[string]string `json:"files"`
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// PathKey is how two paths are compared: slash-separated, and without case where the file system has none (Windows
// and macOS), so a path spelt differently by one run and the next is still the same file.
func PathKey(p string, fold bool) string {
	p = filepath.ToSlash(p)
	if fold {
		return strings.ToLower(p)
	}
	return p
}

// record returns the placed.json of t, the tree without it.
func (t tree) record(pkg, commit string) ([]byte, error) {
	rec := Record{Package: pkg, Commit: commit, Files: map[string]string{}}
	for p, f := range t {
		rec.Files[p] = sum(f.data)
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	return append(data, '\n'), err
}

// readTree reads a folder into the tree under prefix, skipping .git; it copies file contents, never links.
func (t tree) readTree(src, prefix string) error {
	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if e.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		info, err := e.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		t[path.Join(prefix, filepath.ToSlash(rel))] = file{data, info.Mode().Perm()&0o111 != 0}
		return nil
	})
}

// diskHashes reads the hash of every file under dir, by PathKey.
func diskHashes(dir string, fold bool) (map[string]string, error) {
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		got[PathKey(rel, fold)] = sum(data)
		return nil
	})
	return got, err
}

// Current reads the placed .fomo of root: its record, and whether every recorded file is there unchanged. A missing,
// unreadable or damaged tree is not whole.
func Current(root string, fold bool) (Record, bool) {
	dir := filepath.Join(root, Dir)
	var rec Record
	data, err := os.ReadFile(filepath.Join(dir, recordFile))
	if err != nil || json.Unmarshal(data, &rec) != nil || rec.Package == "" {
		return Record{}, false
	}
	disk, err := diskHashes(dir, fold)
	if err != nil {
		return rec, false
	}
	for p, h := range rec.Files {
		if disk[PathKey(p, fold)] != h {
			return rec, false
		}
	}
	return rec, true
}

// sameAsDisk reports whether the folder holds exactly the files of t, with the same contents. Folders it holds that
// t does not are not compared; a new tree replaces them whole.
func (t tree) sameAsDisk(dir string, fold bool) bool {
	disk, err := diskHashes(dir, fold)
	if err != nil || len(disk) != len(t) {
		return false
	}
	for p, f := range t {
		if disk[PathKey(p, fold)] != sum(f.data) {
			return false
		}
	}
	return true
}

// write puts the tree into dir, the record last: it is then the newest file, and a tree without it is not whole.
func (t tree) write(dir string) error {
	paths := make([]string, 0, len(t))
	for p := range t {
		if p != recordFile {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	for _, p := range append(paths, recordFile) {
		f := t[p]
		target := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if f.exec {
			mode = 0o755
		}
		if err := os.WriteFile(target, f.data, mode); err != nil {
			return err
		}
	}
	return nil
}
