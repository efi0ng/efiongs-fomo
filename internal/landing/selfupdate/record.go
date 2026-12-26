package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
)

// File names in the daemon's folder.
const (
	ToolsFile  = "tools.json"
	FailedFile = "update-failed.txt"
)

// Failure is the last tip of a project that failed its check: its commit, and the commit the copy was put back on.
type Failure struct {
	Commit string  `json:"commit"`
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

// Record is tools.json: what the daemon runs, for the monitor and the box's status. Commit is the first project's copy
// and UpdatingTo the commit a move is under way to; Package and PackageFailure are the Factory package's. A key never
// goes missing: an absent value is null.
type Record struct {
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
	if err := writeFile(filepath.Join(u.Dir, ToolsFile), data, 0o644); err != nil {
		return err
	}
	if r.Package != nil { // what the daemon runs, for the pods it rents: the copies may hold a candidate
		if err := u.noteRunning(*r.Package); err != nil {
			u.say("%v", err)
		}
	}
	return nil
}

// noteRunning writes the release the daemon runs into every copy, for the pods it rents; the first failure is returned.
func (u *Updater) noteRunning(pkg string) error {
	for _, p := range u.holders() {
		if err := agentproject.NoteRunning(p.Checkout, pkg); err != nil {
			return fmt.Errorf("could not note the running release in %s: %w", p.Checkout, err)
		}
	}
	return nil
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

// failedKey names a commit that failed in one project's copy. A line of the failed file is "<repo> <commit>"; a line of one
// word is a commit an earlier daemon recorded for no project in particular, and holds for every project.
func failedKey(repo, commit string) string { return repo + " " + commit }

// failedTips are the commits that failed their check, by project: one is not moved to again, and a tip that is another
// commit is.
func (u *Updater) failedTips() map[string]bool {
	out := map[string]bool{}
	data, err := os.ReadFile(filepath.Join(u.Dir, FailedFile))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Fields(line); len(f) == 1 {
			out[f[0]] = true
		} else if len(f) == 2 {
			out[failedKey(f[0], f[1])] = true
		}
	}
	return out
}

// failedIn says a tip failed in this project's copy.
func failedIn(failed map[string]bool, repo, tip string) bool {
	return failed[tip] || failed[failedKey(repo, tip)]
}

func (u *Updater) addFailed(repo, commit string) error {
	f, err := os.OpenFile(filepath.Join(u.Dir, FailedFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(failedKey(repo, commit) + "\n")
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

// FromFile names the note of where a project's release copy was before a move: "<repo> <commit>". It is written before the
// record says updating_to and dropped after the record is cleared, so no crash leaves updating_to without it; it exists only
// while a move is under way, so a daemon that ends in the middle of one can put the copy back.
const FromFile = "updating-from.txt"

func (u *Updater) noteFrom(mv move) error {
	return writeFile(filepath.Join(u.Dir, FromFile), []byte(mv.project.Repo+" "+mv.old+"\n"), 0o644)
}

func (u *Updater) dropFrom() { _ = os.Remove(filepath.Join(u.Dir, FromFile)) }

// undoMove puts back the release copy of a move the daemon did not finish, from the note of the move or, for the first
// project, from the commit the record holds when that copy has the commit. It says whether the copy is back (and the
// note dropped); when it is not, the note and the record's updating_to stay, so the next start tries again.
func (u *Updater) undoMove(ctx context.Context, rec Record) bool {
	repo, commit, noted := u.Projects[0].Repo, rec.Commit, false
	// Nothing moved under this program is what a record with no note and a commit the copy lacks shows (a record the
	// earlier daemon left, or a crash before the note): there is nothing to undo, and Begin refreshes the record.
	if data, err := os.ReadFile(filepath.Join(u.Dir, FromFile)); err == nil {
		if r, c, ok := strings.Cut(strings.TrimSpace(string(data)), " "); ok {
			repo, commit, noted = r, c, true
		}
	}
	for _, p := range u.Projects {
		if p.Repo != repo {
			continue
		}
		if commit == "" {
			break
		}
		if !noted {
			if code, _ := u.git(ctx, p.Checkout, "cat-file", "-e", commit+"^{commit}"); code != 0 {
				u.say("updating_to was set and no note says where %s was; the recorded commit is not in its copy, which is left as it is", repo)
				return true
			}
		}
		if code, text := u.git(ctx, p.Checkout, "checkout", "-q", "-f", "--detach", commit); code != 0 {
			u.say("could not put %s back after a move cut short: %s", repo, why(text))
			return false
		}
		u.say("a move of %s to %s was cut short; it is back on %s and tried again", repo, short(str(rec.UpdatingTo)), short(commit))
		u.dropFrom()
		return true
	}
	u.say("a move to %s was cut short but the daemon has no project %s any more; it cannot be undone here and the note is dropped", short(str(rec.UpdatingTo)), repo)
	u.dropFrom()
	return true
}
