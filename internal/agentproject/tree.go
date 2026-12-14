package agentproject

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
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
	Package string `json:"package"`
	Commit  string `json:"commit"`
	// Layout is LayoutVersion when placed; a record without it is from before there was one.
	Layout int `json:"layout,omitempty"`
	// Config is ConfigHash of the [agents] table the tree was rendered from.
	Config string            `json:"config,omitempty"`
	Files  map[string]string `json:"files"`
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
func (t tree) record(pkg, commit, config string) ([]byte, error) {
	rec := Record{Package: pkg, Commit: commit, Layout: LayoutVersion, Config: config, Files: map[string]string{}}
	for p, f := range t {
		rec.Files[p] = sum(f.data)
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	return append(data, '\n'), err
}

// bytecode reports whether a file or folder is Python's compiled bytecode (a __pycache__ folder, a .pyc file), which
// importing a placed script writes beside it. Neither the tree nor its comparison with the disk counts it, so an
// import does not make the next run place .fomo again.
func bytecode(e fs.DirEntry) bool {
	if e.IsDir() {
		return e.Name() == "__pycache__"
	}
	return strings.HasSuffix(e.Name(), ".pyc")
}

// readTree reads a folder into the tree under prefix, skipping .git and Python bytecode; it copies file contents,
// never links.
func (t tree) readTree(src, prefix string) error {
	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if e.Name() == ".git" || bytecode(e) {
				return filepath.SkipDir
			}
			return nil
		}
		if bytecode(e) {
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

// diskHashes reads the hash of every file under dir, by PathKey, leaving out Python bytecode.
func diskHashes(dir string, fold bool) (map[string]string, error) {
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if bytecode(e) {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			return nil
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

// ConfigHash is the SHA-256 of what placing takes from the [agents] table besides the release: the models, optional
// skills and harnesses. A tree rendered from other choices is out of date.
func ConfigHash(cfg agentconf.Config) string {
	data, _ := json.Marshal(struct {
		Optional, Harnesses []string
		Harness             map[string]agentconf.Harness
	}{cfg.Optional, cfg.Harnesses, cfg.Harness}) // map keys are written sorted
	return sum(data)
}

// Meets reports whether the placed .fomo of root is whole, in the current layout, rendered from cfg's choices and of a
// release cfg's requirement accepts. It reads nothing from the network.
func Meets(root string, cfg agentconf.Config, fold bool) bool {
	rec, whole := Current(root, fold)
	return whole && rec.Layout >= LayoutVersion && rec.Config == ConfigHash(cfg) && cfg.Require().Matches(rec.Package)
}
