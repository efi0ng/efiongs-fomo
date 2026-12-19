package selfupdate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// Update is the loop's hook. It looks when it is time (at the start, every LookEvery, and at once when forced or when a
// look had to wait), and an update starts only while the job service runs no job. While only this daemon's own tests
// run, the projects start nothing new, so they end; any other job makes it wait and landings go on. It says whether
// the program was replaced. A failure of the update is recorded and said, never returned.
func (u *Updater) Update(ctx context.Context, forced bool) (bool, error) {
	if !u.mu.TryLock() {
		return false, nil // another loop is updating; Holding keeps the tests back
	}
	defer u.mu.Unlock()
	if u.swapped.Load() {
		return false, nil
	}
	now := u.Now()
	if !(forced || u.waiting || u.last.IsZero() || now.Sub(u.last) >= LookEvery) {
		return false, nil
	}
	running, err := u.Jobs.Running(ctx)
	if err != nil || len(running) > 0 {
		u.waiting = true
		u.hold.Store(err == nil && u.onlyOwn(running))
		if !u.said {
			u.said = true
			u.say("a job runs, or the job service does not answer; the update waits and looks again on a later pass")
		}
		return false, nil
	}
	u.waiting, u.said, u.last = false, false, now
	u.hold.Store(true)
	swapped := u.update(ctx)
	if !swapped {
		u.hold.Store(false)
	}
	return swapped, nil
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

func (u *Updater) update(ctx context.Context) bool {
	rec := u.readRecord()
	mv := u.findMove(ctx)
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
	u.say("moving %s from %s to %s", mv.project.Repo, orCommit(mv.oldTag, mv.old), mv.tag)
	got, reason := done, ""
	var placed string
	if code, text := u.git(ctx, mv.project.Checkout, "checkout", "-q", "-f", "--detach", mv.tag); code != 0 {
		got, reason = refused, "checkout failed: "+why(text)
	} else {
		got, reason, placed = u.bring(ctx, rec, true)
	}
	switch got {
	case done:
		u.finish(ctx, rec, placed)
		return true
	case transient:
		u.rollback(ctx, mv, false)
		u.say("%s; %s stays on %s and is tried again at the next look", reason, mv.project.Repo, orCommit(mv.oldTag, mv.old))
		rec.UpdatingTo = nil
		u.save(rec)
		return false
	}
	u.rollback(ctx, mv, true)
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
			return refused, differ, placed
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
	if err := u.replace(program, filepath.Join(first, filepath.FromSlash(launcher.PinFile))); err != nil {
		return refused, "the program could not be replaced: " + err.Error(), placed
	}
	return done, "", placed
}

// placed is the package every project's .fomo holds; differ names the projects when they hold different ones.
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
		parts = append(parts, strings.Join(seen[pkg], ", ")+" pick "+pkg)
	}
	return u.placedFirst(), "projects pick different Factory releases (" + strings.Join(parts, "; ") + ")"
}

func (u *Updater) placedFirst() string { return placedPackage(u.Projects[0].Checkout) }

// replace puts the new program at the start path with the pins it was released with beside it: each is written
// whole and then renamed, and the old pins come back when the program cannot be replaced.
func (u *Updater) replace(program, pin string) error {
	exe, err := os.ReadFile(program)
	if err != nil {
		return err
	}
	pins, err := os.ReadFile(pin)
	if err != nil {
		return err
	}
	pinCopy := u.Program + PinsSuffix
	oldPins, _ := os.ReadFile(pinCopy)
	if err := writeFile(pinCopy, pins, 0o644); err != nil {
		return err
	}
	if err := writeFile(u.Program, exe, 0o755); err != nil {
		if oldPins != nil {
			_ = writeFile(pinCopy, oldPins, 0o644)
		}
		return err
	}
	return nil
}

// PinsSuffix names the copy of the pins beside the start path: the tools the program was released with.
const PinsSuffix = ".pins.json"
