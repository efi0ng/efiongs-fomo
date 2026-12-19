package selfupdate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// File names in the daemon's folder.
const (
	ToolsFile  = "tools.json"
	FailedFile = "update-failed.txt"
)

// Failure is the last failed project release.
type Failure struct {
	Tag    string  `json:"tag"`
	BackTo *string `json:"back_to"`
	At     string  `json:"at"`
	Reason string  `json:"reason"`
}

// PackageFailure is the last failed Factory package release: it is not tried again until a newer one is placed.
type PackageFailure struct {
	Package string `json:"package"`
	At      string `json:"at"`
	Reason  string `json:"reason"`
}

// Record is tools.json: what the daemon runs, for the monitor and the box's status. Tag is the project's release, as
// before; Package and PackageFailure are the Factory package's. A key never goes missing: an absent value is null.
type Record struct {
	Tag            *string         `json:"tag"`
	Commit         string          `json:"commit"`
	UpdatedAt      *string         `json:"updated_at"`
	UpdatingTo     *string         `json:"updating_to"`
	Failure        *Failure        `json:"failure"`
	Package        *string         `json:"package"`
	PackageFailure *PackageFailure `json:"package_failure"`
}

func timeText(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.999999-07:00") }

func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (u *Updater) readRecord() Record {
	var r Record
	if data, err := os.ReadFile(filepath.Join(u.Dir, ToolsFile)); err == nil {
		_ = json.Unmarshal(data, &r)
	}
	return r
}

// writeRecord replaces tools.json whole, so a reader never sees half of it.
func (u *Updater) writeRecord(r Record) error {
	data, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(u.Dir, ToolsFile), data, 0o644)
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (u *Updater) failedTags() map[string]bool {
	out := map[string]bool{}
	data, err := os.ReadFile(filepath.Join(u.Dir, FailedFile))
	if err != nil {
		return out
	}
	for _, tag := range strings.Fields(string(data)) {
		out[tag] = true
	}
	return out
}

func (u *Updater) addFailed(tag string) error {
	f, err := os.OpenFile(filepath.Join(u.Dir, FailedFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(tag + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// placedPackage is the package release a checkout's .fomo holds ("" when it has none).
func placedPackage(checkout string) string {
	data, err := os.ReadFile(filepath.Join(checkout, ".fomo", "placed.json"))
	if err != nil {
		return ""
	}
	var p struct {
		Package string `json:"package"`
	}
	if err := json.Unmarshal(data, &p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ""
	}
	return p.Package
}

// PlacedPackages is each project's placed package release, for `landing daemon check`.
func PlacedPackages(checkouts []string) []string {
	out := make([]string, len(checkouts))
	for i, c := range checkouts {
		out[i] = placedPackage(c)
	}
	return out
}
