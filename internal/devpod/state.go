package devpod

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// FileState keeps one small file for each pod, in a folder of this user's: an address and a host key, never a secret.
type FileState struct{ Dir string }

func (s FileState) path(name string) string { return filepath.Join(s.Dir, name+".json") }

func (s FileState) Save(name string, a Access) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.path(name), data, 0o600)
}

func (s FileState) Load(name string) (Access, bool) {
	var a Access
	data, err := os.ReadFile(s.path(name))
	if err != nil || json.Unmarshal(data, &a) != nil {
		return Access{}, false
	}
	return a, true
}

// Saved is when the pod's record was written (the file's time).
func (s FileState) Saved(name string) (time.Time, bool) {
	fi, err := os.Stat(s.path(name))
	if err != nil {
		return time.Time{}, false
	}
	return fi.ModTime(), true
}

func (s FileState) Delete(name string) { _ = os.Remove(s.path(name)) }

func (s FileState) Names() []string {
	files, _ := filepath.Glob(filepath.Join(s.Dir, "*.json"))
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = strings.TrimSuffix(filepath.Base(f), ".json")
	}
	return names
}
