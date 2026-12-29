package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// Update is the loop's hook. Two looks are made, each when it is due: at the start, every LookEvery, and for the
// projects' tips at once when forced (the daemon settled a merge) and for the release when LookForRelease asked. Neither
// installs anything: the tip look fetches the target, the release look asks the package repository's tags and range file.
// A move or an update starts only while the job
// service runs no job; the projects start nothing new once a newer tip or release is known, and only while this
// daemon's own tests are what runs, so they end; any other job makes it wait and landings go on. A project's move is
// light (the copy, then the daemon's check of its settings): it restarts nothing. A newer Factory release is the heavy
// update, which swaps the program. It says whether the program was replaced. A failure is recorded and said, never
// returned.
func (u *Updater) Update(ctx context.Context, forced bool) (bool, error) {
	if forced {
		u.forced.Store(true) // kept until a loop serves it: the loop holding the lock may be past its look already
	}
	if !u.mu.TryLock() {
		return false, nil // another loop is updating; Holding keeps the tests back
	}
	defer u.mu.Unlock()
	if u.swapped.Load() {
		return false, nil
	}
	forced = u.forced.Swap(false) || forced
	// A move cut short that could not be undone is tried again before anything is looked at, but only with no job
	// running and under the start guard: the undo checks the old commit out of the same copy a job reads.
	undo := u.readRecord().UpdatingTo != nil
	u.undoing = undo
	if !undo && !u.refresh(ctx, forced) {
		u.hold.Store(false)
		return false, nil
	}
	if u.busy(ctx) { // a start slipping in during this wait only lengthens it
		return false, nil
	}
	u.gate.Lock()
	u.hold.Store(true)
	busy := u.busy(ctx) // a loop that took its Guard just before the hold may have started a test: a move beside it never
	u.gate.Unlock()
	if busy {
		return false, nil
	}
	if undo {
		if u.undoPending(ctx) { // the tip that failed its check is still checked out: no job starts on it
			return false, nil
		}
		u.undoing = false
		if !u.refresh(ctx, forced) {
			u.hold.Store(false)
			return false, nil
		}
	}
	u.said = false
	for _, mv := range u.found {
		if u.moveProject(ctx, u.readRecord(), mv) { // a copy left on a tip that failed: no further move, no release, and the hold stays
			u.found, u.undoing = nil, true
			return false, nil
		}
	}
	u.found = nil
	swapped := false
	if u.newer != "" {
		swapped = u.updateRelease(ctx)
		u.newer = ""
	}
	if !swapped {
		u.hold.Store(false)
	}
	return swapped, nil
}

// refresh makes the looks that are due and says whether a move or a release is known.
func (u *Updater) refresh(ctx context.Context, forced bool) bool {
	now := u.Now()
	if forced || u.tipAt.IsZero() || now.Sub(u.tipAt) >= LookEvery { // while it waits, the look is made again every LookEvery
		u.found, u.tipAt = u.findMoves(ctx), now
	}
	// An asked look waits while a release is known: one that cannot read the tags would drop the release.
	if u.relAt.IsZero() || now.Sub(u.relAt) >= LookEvery || u.wanted.Load() && !u.fruitless && u.newer == "" {
		u.wanted.Store(false) // before the look: one asked for while it is made is kept for the next
		u.fruitless = false
		u.newer, u.relAt = u.findRelease(ctx), now
	}
	return len(u.found) > 0 || u.newer != ""
}

// busy says whether the job service runs a job or does not answer, and then sets the hold for the wait: held only
// when a newer tip or release is known and only this daemon's own tests run.
func (u *Updater) busy(ctx context.Context) bool {
	running, err := u.Jobs.Running(ctx)
	if err == nil && len(running) == 0 {
		return false
	}
	u.hold.Store(err == nil && (len(u.found) > 0 || u.newer != "" || u.undoing) && u.onlyOwn(running))
	if !u.said {
		u.said = true
		u.say("a job runs, or the job service does not answer; the update waits and looks again on a later pass")
	}
	return true
}

func (u *Updater) onlyOwn(running []daemon.Job) bool {
	for _, j := range running {
		if !slices.Contains(u.Kinds, j.Kind) {
			return false
		}
	}
	return true
}

type outcome int

const (
	nothing   outcome = iota // nothing newer
	done                     // the program was replaced
	transient                // not done and not the release's fault: tried again at the next look
	refused                  // the release failed: not tried again
)

type move struct {
	project Project
	tip     string // the commit to move to
	old     string // the commit before
}

// updateRelease brings the Factory release the host's choice allows: the install, the new program's check, the set-up and
// the replacing of the program.
func (u *Updater) updateRelease(ctx context.Context) bool {
	rec := u.readRecord()
	got, reason, placed := u.bring(ctx, rec)
	switch got {
	case done:
		u.finish(ctx, rec, placed)
		return true
	case refused:
		rec.PackageFailure = &PackageFailure{Package: placed, At: timeText(u.Now()), Reason: reason}
		u.say("package %s failed (%s); the daemon and its tools stay as they were", placed, reason)
		u.save(rec)
	case nothing:
		u.fruitless = true
	case transient:
		u.fruitless = true
		u.say("%s; tried again at the next look", reason)
	}
	return false
}

// save writes the record and says whether it did.
func (u *Updater) save(rec Record) bool {
	if err := u.writeRecord(rec); err != nil {
		u.say("could not write %s: %v", ToolsFile, err)
		return false
	}
	return true
}

// moveProject moves a project's release copy to the tip of its target and has the running program check the moved
// settings; a failure puts the old commit back and records the tip, so it is not tried again until the target moves. Nothing
// else changes: no install, no set-up, no new program, no restart. The copy is touched only once the note of where it was and
// the record's updating_to are both written, and the note is dropped only after the record is cleared, so a crash never
// leaves the undo without both. It says whether the copy is left on a tip that failed (the put-back failed): the undo is then
// pending and nothing else moves.
func (u *Updater) moveProject(ctx context.Context, rec Record, mv move) (stuck bool) {
	if err := u.noteFrom(mv); err != nil {
		u.say("%s is not moved: could not note where it was: %v", mv.project.Repo, err)
		return false
	}
	moving := rec
	moving.UpdatingTo = ptr(mv.tip)
	if !u.save(moving) {
		u.say("%s is not moved: the move could not be recorded", mv.project.Repo)
		u.dropFrom()
		return false
	}
	u.say("moving %s from %s to %s", mv.project.Repo, short(mv.old), short(mv.tip))
	reason := ""
	if code, text := u.git(ctx, mv.project.Checkout, "checkout", "-q", "-f", "--detach", mv.tip); code != 0 {
		reason = "checkout failed: " + why(text)
	} else if code, text := u.run(ctx, u.Limits.Check, u.Dir, u.Program, "daemon", "check", "--file", u.Daemon, "--project", mv.project.Repo); code != 0 {
		reason = "check of " + mv.project.Repo + " failed (" + strconv.Itoa(code) + "): " + why(text)
	}
	if reason != "" {
		back := u.rollback(ctx, mv)
		if err := u.addFailed(mv.project.Repo, mv.tip); err != nil {
			u.say("could not record %s as failed: %v", short(mv.tip), err)
		}
		rec.UpdatingTo = nil
		if !back { // with the copy not put back the record and the note stay: the undo is tried again
			rec.UpdatingTo = ptr(mv.tip)
		}
		rec.Failure = &Failure{Commit: mv.tip, BackTo: ptr(mv.old), At: timeText(u.Now()), Reason: reason}
		if u.save(rec) && back {
			u.dropFrom()
		}
		if back {
			u.say("%s failed (%s); back on %s", short(mv.tip), reason, short(mv.old))
		} else {
			u.say("%s failed (%s); %s is not back on %s and the undo is tried again", short(mv.tip), reason, mv.project.Repo, short(mv.old))
		}
		return !back
	}
	rec.UpdatingTo, rec.Failure = nil, nil
	if commit := u.head(ctx, u.Projects[0]); commit != rec.Commit {
		rec.Commit, rec.UpdatedAt = commit, ptr(timeText(u.Now()))
	}
	if u.save(rec) {
		u.dropFrom()
	}
	u.say("%s is on %s", mv.project.Repo, short(mv.tip))
	return false
}

func short(commit string) string { return commit[:min(7, len(commit))] }

// rollback puts the old commit back and says whether it did.
func (u *Updater) rollback(ctx context.Context, mv move) bool {
	if code, text := u.git(ctx, mv.project.Checkout, "checkout", "-q", "-f", "--detach", mv.old); code != 0 {
		u.say("could not put %s back: %s", short(mv.old), why(text))
		return false
	}
	return true
}

// finish records the new state once the program is replaced and tells the daemon to stop.
func (u *Updater) finish(ctx context.Context, rec Record, placed string) {
	rec.Commit = u.firstHead(ctx)
	rec.UpdatedAt, rec.UpdatingTo, rec.PackageFailure = ptr(timeText(u.Now())), nil, nil
	if placed != "" {
		rec.Package = ptr(placed)
	}
	u.save(rec)
	u.swapped.Store(true)
	if u.Program == "" {
		u.say("set up on package %s", placed)
	} else {
		u.say("passed its check; restarting on it")
	}
	if u.OnSwap != nil {
		u.OnSwap()
	}
}

// bring is the order of a Factory release: the install in the release folder, the cache for the new pin, the new
// program's check, the set-up, the replacing of the program. refused is the release's fault; transient is not. The
// package the folder now holds is given back.
func (u *Updater) bring(ctx context.Context, rec Record) (outcome, string, string) {
	if err := keepTools(u.Release); err != nil {
		return transient, "the Factory tooling of the release folder could not be kept for an undo: " + err.Error(), ""
	}
	stuck := false // the kept copy is the only good one and stays
	defer func() {
		if !stuck {
			_ = os.RemoveAll(filepath.Join(u.Release, ".fomo") + toolsUndo)
		}
	}()
	restore := func() {
		if err := restoreTools(u.Release); err != nil {
			stuck = true
			u.say("the Factory tooling of the release folder could not be put back: %v", err)
		}
	}
	before := u.placed()
	// The folder is named, since it is no git repository and install finds only a repository by itself.
	install := []string{filepath.Join(u.Release, launcher.BinDir, "fomo"), "fomo-agents", "install", u.Release}
	if code, text := u.run(ctx, u.Limits.Install, u.Release, install...); code != 0 {
		if u.placed() != before { // the package was swapped before the install failed (at the launcher)
			restore()
		}
		return transient, "the install failed in the Factory's release folder: " + why(text), ""
	}
	placed := u.placed()
	if placed == "" || placed == str(rec.Package) || (rec.PackageFailure != nil && rec.PackageFailure.Package == placed) {
		return nothing, "", placed
	}
	program := ""
	if u.Program != "" {
		var got outcome
		var reason string
		if program, got, reason = u.checked(ctx); got != done {
			return got, reason, placed
		}
	} else if running, err := u.Jobs.Running(ctx); err != nil || len(running) > 0 { // the install took a while
		restore()
		return transient, "a job runs, or the job service does not answer", placed
	}
	// takeBack is for a box with no program to keep it on its release: the old tooling is put back and set up again.
	takeBack := func() {
		restore()
		if code, text := u.run(ctx, u.Limits.Setup, u.Dir, u.Setup...); code != 0 {
			u.say("the set-up of the release that was there failed too (%d): %s", code, why(text))
		}
	}
	if code, text := u.run(ctx, u.Limits.Setup, u.Dir, u.Setup...); code != 0 {
		reason := "set-up failed (" + strconv.Itoa(code) + "): " + why(text)
		if u.Program == "" {
			takeBack()
		} else { // the folder's launcher runs what it holds
			restore()
		}
		return refused, reason, placed
	}
	// The pods the daemon rents take the release its note names, so the note is in place before the program is: a failed
	// note leaves the daemon on its release, with the old note.
	if err := u.noteRunning(placed); err != nil {
		if u.Program == "" {
			takeBack()
		}
		u.restoreNote(rec)
		return transient, err.Error(), placed
	}
	if u.Program != "" {
		if err := u.replace(program); err != nil {
			u.restoreNote(rec)
			return refused, "the program could not be replaced: " + err.Error(), placed
		}
	}
	return done, "", placed
}

// checked fills the cache for the placed release's pin and has the new program check every project that runs: the
// program's path and done, else why the release is not taken.
func (u *Updater) checked(ctx context.Context) (string, outcome, string) {
	pin, err := launcher.LoadPin(filepath.Join(u.Release, filepath.FromSlash(launcher.PinFile)))
	if err != nil {
		return "", refused, err.Error()
	}
	ctxFill, cancel := context.WithTimeout(ctx, u.Limits.Fill)
	program, err := u.Fill(ctxFill, pin)
	cancel()
	if err != nil {
		var missing launcher.Missing
		if errors.As(err, &missing) {
			// A tool the running daemon lists is not in the new pin (a renamed or dropped tool): every look would fail the
			// same way, so it is refused once and recorded, and the box stays on its release.
			return "", refused, "the pinned release lacks a tool this daemon lists: " + why(err.Error())
		}
		return "", transient, "the cache is not filled: " + why(err.Error())
	}
	for _, repo := range u.RunningNow() {
		code, text := u.run(ctx, u.Limits.Check, u.Dir, program, "daemon", "check", "--file", u.Daemon, "--project", repo)
		switch {
		case code == daemon.EntryCheckFailed: // one repository's caretaker must not hold back the daemon every repository runs on
			u.say("check of %s, a caretaker entry, failed; the update goes on: %s", repo, why(text))
		case code != 0:
			return "", refused, "check of " + repo + " failed (" + strconv.Itoa(code) + "): " + why(text)
		}
	}
	return program, done, ""
}

// restoreNote puts back the note of the release the daemon runs, after an update that did not replace the program.
func (u *Updater) restoreNote(rec Record) {
	if old := str(rec.Package); old != "" {
		if err := u.noteRunning(old); err != nil {
			u.say("%v", err)
		}
	}
}

// toolsUndo is the suffix of the folder that keeps the release folder's Factory tooling while a release is installed over it; it
// matches the exclude line /.fomo.* like the other notes beside .fomo.
const toolsUndo = ".undo"

// keepTools copies the folder's .fomo aside, for restoreTools.
func keepTools(folder string) error {
	dir := filepath.Join(folder, ".fomo")
	undo := dir + toolsUndo
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil // a copy left behind with no .fomo may be the only one
	}
	if err := os.RemoveAll(undo); err != nil {
		return err
	}
	return os.CopyFS(undo, os.DirFS(dir))
}

// restoreTools puts the folder's .fomo back to what keepTools kept (none when it had none). When it cannot, the kept copy
// is moved to .fomo.kept, which no later look writes over, and the error says where it is.
func restoreTools(folder string) error {
	dir := filepath.Join(folder, ".fomo")
	undo := dir + toolsUndo
	if _, err := os.Stat(undo); errors.Is(err, os.ErrNotExist) {
		return os.RemoveAll(dir)
	}
	err := os.RemoveAll(dir)
	if err == nil {
		err = os.Rename(undo, dir)
	}
	if err == nil {
		return nil
	}
	kept := dir + ".kept"
	if os.Rename(undo, kept) != nil {
		kept = undo
	}
	return fmt.Errorf("%w; the earlier tooling is in %s", err, kept)
}

// placed is the package the release folder's .fomo holds.
func (u *Updater) placed() string { return placedPackage(u.Release) }

// replace puts the new program at the start path: written whole and then renamed, so a service manager never starts half.
func (u *Updater) replace(program string) error {
	exe, err := os.ReadFile(program)
	if err != nil {
		return err
	}
	return writeFile(u.Program, exe, 0o755)
}
