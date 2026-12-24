package selfupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// Update is the loop's hook. It looks when it is time (at the start, every LookEvery, and at once when forced or when a
// look had to wait), and an update starts only while the job service runs no job. The look at the project's release
// tags is cheap and runs first: the projects start nothing new only once it has found a newer tag, and only while this
// daemon's own tests are what runs, so they end; any other job makes it wait and landings go on. A newer Factory
// package can be known only by installing it, so that look holds the projects just for the install, after the job
// service has been seen to run nothing, never while it waits. It says whether the program was replaced. A failure of
// the update is recorded and said, never returned.
func (u *Updater) Update(ctx context.Context, forced bool) (bool, error) {
	if !u.mu.TryLock() {
		return false, nil // another loop is updating; Holding keeps the tests back
	}
	defer u.mu.Unlock()
	if u.swapped.Load() {
		return false, nil
	}
	if u.undoPending(ctx) { // a move cut short that could not be undone: tried again before anything is looked at
		return false, nil
	}
	now := u.Now()
	if !(forced || u.waiting || u.last.IsZero() || now.Sub(u.last) >= LookEvery) {
		return false, nil
	}
	if forced || now.Sub(u.lookedAt) >= LookEvery { // while it waits, the look is made again every LookEvery
		u.found, u.lookedAt = u.findMove(ctx), now
	}
	if u.busy(ctx) { // a start slipping in during this wait only lengthens it
		return false, nil
	}
	u.gate.Lock()
	u.hold.Store(true)
	busy := u.busy(ctx) // a loop that took its Guard just before the hold may have started a test: install beside it never
	u.gate.Unlock()
	if busy {
		return false, nil
	}
	u.waiting, u.said, u.lookedAt, u.last = false, false, time.Time{}, now
	swapped := u.update(ctx, u.found)
	u.found = nil
	if !swapped {
		u.hold.Store(false)
	}
	return swapped, nil
}

// busy says whether the job service runs a job or does not answer, and then sets the hold for the wait: held only
// when a newer release is known and only this daemon's own tests run.
func (u *Updater) busy(ctx context.Context) bool {
	running, err := u.Jobs.Running(ctx)
	if err == nil && len(running) == 0 {
		return false
	}
	u.waiting = true
	u.hold.Store(err == nil && u.found != nil && u.onlyOwn(running))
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
	tag     string
	old     string // the commit before
	oldTag  string
}

func (u *Updater) update(ctx context.Context, mv *move) bool {
	rec := u.readRecord()
	if mv != nil {
		return u.bringProject(ctx, rec, *mv)
	}
	got, reason, placed := u.bring(ctx, rec, false)
	switch got {
	case done:
		u.finish(ctx, rec, placed)
		return true
	case refused:
		rec.PackageFailure = &PackageFailure{Package: placed, At: timeText(u.Now()), Reason: reason}
		u.say("package %s failed (%s); the daemon and its tools stay as they were", placed, reason)
		u.save(rec)
	case transient:
		u.say("%s; tried again at the next look", reason)
	}
	return false
}

func (u *Updater) save(rec Record) {
	if err := u.writeRecord(rec); err != nil {
		u.say("could not write %s: %v", ToolsFile, err)
	}
}

// bringProject moves a project's release copy to a newer tag and brings the rest; a failure puts the old release back.
func (u *Updater) bringProject(ctx context.Context, rec Record, mv move) bool {
	moving := rec
	moving.UpdatingTo = ptr(mv.tag)
	u.save(moving)
	u.noteFrom(mv)
	u.say("moving %s from %s to %s", mv.project.Repo, orCommit(mv.oldTag, mv.old), mv.tag)
	got, reason := done, ""
	var placed string
	underRefused := false
	if code, text := u.git(ctx, mv.project.Checkout, "checkout", "-q", "-f", "--detach", mv.tag); code != 0 {
		got, reason = refused, "checkout failed: "+why(text)
	} else {
		got, reason, placed = u.bring(ctx, rec, true)
		underRefused = placed != "" && rec.PackageFailure != nil && rec.PackageFailure.Package == placed
	}
	if got == refused && underRefused {
		// The package was refused before and this release fails under it: it may be the package's fault, so the release
		// is not recorded as failed; the pair is remembered and neither held for nor installed again.
		u.rollback(ctx, mv, true)
		u.dropFrom()
		failure := *rec.PackageFailure
		failure.Tags = append(slices.Clone(failure.Tags), mv.tag)
		rec.PackageFailure, rec.UpdatingTo = &failure, nil
		u.save(rec)
		u.say("%s failed (%s) under package %s, which was refused before; %s stays on %s and is not tried again with that package", mv.tag, reason, placed, mv.project.Repo, orCommit(mv.oldTag, mv.old))
		return false
	}
	switch got {
	case done:
		u.finish(ctx, rec, placed)
		return true
	case transient:
		u.rollback(ctx, mv, false)
		u.dropFrom()
		u.say("%s; %s stays on %s and is tried again at the next look", reason, mv.project.Repo, orCommit(mv.oldTag, mv.old))
		rec.UpdatingTo = nil
		u.save(rec)
		return false
	}
	u.rollback(ctx, mv, true)
	u.dropFrom()
	if err := u.addFailed(mv.tag); err != nil {
		u.say("could not record %s as failed: %v", mv.tag, err)
	}
	rec.UpdatingTo = nil
	rec.Failure = &Failure{Tag: mv.tag, BackTo: ptr(mv.oldTag), At: timeText(u.Now()), Reason: reason}
	u.save(rec)
	u.say("%s failed (%s); back on %s", mv.tag, reason, orCommit(mv.oldTag, mv.old))
	return false
}

func orCommit(tag, commit string) string {
	if tag != "" {
		return tag
	}
	return commit[:min(7, len(commit))]
}

// rollback puts the old release back; setup runs again after a failure that may have reached the box, so it matches.
func (u *Updater) rollback(ctx context.Context, mv move, setup bool) {
	if code, text := u.git(ctx, mv.project.Checkout, "checkout", "-q", "-f", "--detach", mv.old); code != 0 {
		u.say("could not put %s back: %s", mv.oldTag, why(text))
	}
	if setup {
		if code, text := u.run(ctx, u.Limits.Setup, u.Dir, u.Setup...); code != 0 {
			u.say("the set-up on the old release failed (%d): %s", code, why(text))
		}
	}
}

// finish records the new state once the program is replaced and tells the daemon to stop.
func (u *Updater) finish(ctx context.Context, rec Record, placed string) {
	rec.Tag = ptr(u.currentTag(ctx, u.Projects[0]))
	rec.Commit = u.head(ctx, u.Projects[0])
	rec.UpdatedAt, rec.UpdatingTo, rec.Failure, rec.PackageFailure = ptr(timeText(u.Now())), nil, nil, nil
	u.dropFrom()
	if placed != "" {
		rec.Package = ptr(placed)
	}
	u.save(rec)
	u.swapped.Store(true)
	u.say("passed its check; restarting on it")
	if u.OnSwap != nil {
		u.OnSwap()
	}
}

// bring is the order after the project release: the install in each checkout, the cache for the new pins, the new
// program's check, the set-up, the replacing of the program. refused is the release's fault; transient is not. The
// package the checkouts now hold is given back.
func (u *Updater) bring(ctx context.Context, rec Record, project bool) (outcome, string, string) {
	for _, p := range u.Projects {
		bin := filepath.Join(p.Checkout, launcher.BinDir, "fomo")
		if code, text := u.run(ctx, u.Limits.Install, p.Checkout, bin, "fomo-agents", "install"); code != 0 {
			if project {
				return refused, "install failed in " + p.Repo + ": " + why(text), ""
			}
			return transient, "the install failed in " + p.Repo + ": " + why(text), ""
		}
	}
	placed, differ := u.placed()
	if differ != "" {
		if project {
			return refused, differ, "" // the projects' disagreement is the release's, not one package's fault
		}
		return transient, differ + "; the daemon keeps its release", placed
	}
	if !project && (placed == "" || placed == str(rec.Package) || (rec.PackageFailure != nil && rec.PackageFailure.Package == placed)) {
		return nothing, "", placed
	}
	first := u.Projects[0].Checkout
	pin, err := launcher.LoadPin(filepath.Join(first, filepath.FromSlash(launcher.PinFile)))
	if err != nil {
		return refused, err.Error(), placed
	}
	ctxFill, cancel := context.WithTimeout(ctx, u.Limits.Fill)
	program, err := u.Fill(ctxFill, pin)
	cancel()
	if err != nil {
		var missing launcher.Missing
		if errors.As(err, &missing) {
			// A tool the running daemon lists is not in the new pin (a renamed or dropped tool): every look would fail the
			// same way, so it is refused once and recorded, and the box stays on its release.
			return refused, "the pinned release lacks a tool this daemon lists: " + why(err.Error()), placed
		}
		return transient, "the cache is not filled: " + why(err.Error()), placed
	}
	for _, repo := range u.RunningNow() {
		code, text := u.run(ctx, u.Limits.Check, u.Dir, program, "daemon", "check", "--file", u.Daemon, "--project", repo)
		if code != 0 {
			return refused, "check of " + repo + " failed (" + strconv.Itoa(code) + "): " + why(text), placed
		}
	}
	if code, text := u.run(ctx, u.Limits.Setup, u.Dir, u.Setup...); code != 0 {
		return refused, "set-up failed (" + strconv.Itoa(code) + "): " + why(text), placed
	}
	if err := u.replace(program); err != nil {
		return refused, "the program could not be replaced: " + err.Error(), placed
	}
	return done, "", placed
}

// placed is the package every project's .fomo holds; differ names the projects when they hold different ones. The box's own choice
// (the host file) gives every copy the same release, so a difference is only a guard: something has put a copy outside the choice.
func (u *Updater) placed() (placed, differ string) {
	seen := map[string][]string{}
	var order []string
	for _, p := range u.Projects {
		pkg := placedPackage(p.Checkout)
		if _, ok := seen[pkg]; !ok {
			order = append(order, pkg)
		}
		seen[pkg] = append(seen[pkg], p.Repo)
	}
	if len(order) == 1 {
		return order[0], ""
	}
	var parts []string
	for _, pkg := range order {
		parts = append(parts, strings.Join(seen[pkg], ", ")+" hold "+pkg)
	}
	return u.placedFirst(), "projects hold different Factory releases (" + strings.Join(parts, "; ") + "); the box's choice puts one release in every copy, so this is a guard"
}

func (u *Updater) placedFirst() string { return placedPackage(u.Projects[0].Checkout) }

// replace puts the new program at the start path: written whole and then renamed, so a service manager never starts half.
func (u *Updater) replace(program string) error {
	exe, err := os.ReadFile(program)
	if err != nil {
		return err
	}
	return writeFile(u.Program, exe, 0o755)
}
