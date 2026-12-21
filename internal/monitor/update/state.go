package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// State is what the updater keeps between runs, in the Monitor's folder.
type State struct {
	// Held are releases that are not installed again by themselves: one whose window did not come up, one that was left by Go back.
	// The Install button offers the newest of them.
	Held []string `json:"held,omitempty"`
	// Failure is why the last update stopped, in words; empty after a run that went through.
	Failure string `json:"failure,omitempty"`
}

func statePath(dir string) string { return filepath.Join(dir, "update.json") }

// LoadState reads the state; a missing or damaged file reads as nothing held.
func LoadState(dir string) State {
	var s State
	if data, err := os.ReadFile(statePath(dir)); err != nil || json.Unmarshal(data, &s) != nil {
		return State{}
	}
	return s
}

// Save writes the state, readable by the user alone.
func (s State) Save(dir string) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return privatefile.Write(statePath(dir), data)
}

// Holds says whether tag is held.
func (s State) Holds(tag string) bool { return slices.Contains(s.Held, tag) }

func (s State) with(tag string) State {
	if !s.Holds(tag) {
		s.Held = append(slices.Clone(s.Held), tag)
	}
	return s
}

func (s State) without(tag string) State {
	s.Held = slices.DeleteFunc(slices.Clone(s.Held), func(t string) bool { return t == tag })
	return s
}

// readyPath is the file a window writes when it is up; the pid is the window's own, so a swap reads only the program it started.
func readyPath(dir string, pid int) string {
	return filepath.Join(dir, "ready-"+strconv.Itoa(pid))
}

// MarkReady is the window's report that it is up: the updater waits for this file. Older reports are removed first.
func MarkReady(dir string) {
	old, _ := filepath.Glob(filepath.Join(dir, "ready-*"))
	for _, f := range old {
		_ = os.Remove(f)
	}
	_ = privatefile.Write(readyPath(dir, os.Getpid()), nil)
}

func isReady(dir string, pid int) bool {
	_, err := os.Stat(readyPath(dir, pid))
	return err == nil
}
