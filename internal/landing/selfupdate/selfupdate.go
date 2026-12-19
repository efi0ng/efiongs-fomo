// Package selfupdate is how a landing daemon updates itself: it follows its projects' own release tags, then the
// Factory package within each project's range, and swaps its program only after the new one has passed its own check.
// Every fact of a project (the tags it releases, its folders) is given; this package names none.
package selfupdate

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// RestartExit is the exit code of a daemon that swapped its program: it is non-zero because a service manager restarts
// a failed unit, not one that ended cleanly.
const RestartExit = 75

// LookEvery is how often the daemon looks for a newer release.
const LookEvery = 10 * time.Minute

// Limits are the time each part of an update has; they sit outside the landing loop's own call limit.
type Limits struct{ Git, Install, Fill, Check, Setup time.Duration }

// DefaultLimits are the limits of a real daemon.
var DefaultLimits = Limits{Git: time.Minute, Install: 10 * time.Minute, Fill: 20 * time.Minute, Check: 3 * time.Minute, Setup: 25 * time.Minute}

// Project is what an update needs of a project: its release copy and the line of releases to follow (nil: it follows
// only the package).
type Project struct {
	Repo     string
	Checkout string
	Line     *release.Line
}

// Updater updates one daemon. It is shared by every project's loop: Run is its hook, Holding says whether the
// projects start no new test.
type Updater struct {
	Dir      string // the daemon's folder: tools.json and update-failed.txt
	Daemon   string // the daemon's file, which the new program checks
	Program  string // the start path: the program the service manager starts, replaced by a copy
	Setup    []string
	Projects []Project
	Kinds    []string // the job kinds of this daemon's tests
	Jobs     interface {
		Running(ctx context.Context) ([]daemon.Job, error)
	}
	Git  func(ctx context.Context, dir string, args ...string) (int, string)
	Exec func(ctx context.Context, dir string, argv ...string) (int, string)
	// Fill puts the programs of the pin into the cache and gives the path of the daemon's own.
	Fill       func(ctx context.Context, pin *manifest.Manifest) (string, error)
	RunningNow func() []string // the projects that run now
	OnSwap     func()          // called once the program is replaced: the daemon stops its loops and exits with RestartExit
	Now        func() time.Time
	Say        func(string)
	Limits     Limits

	mu            sync.Mutex
	hold, swapped atomic.Bool
	last          time.Time
	waiting, said bool
	undoSaid      bool
	lookedAt      time.Time // the last look at the project's release tags
	found         *move     // the newer release of a project, when it found one
	skipped       map[string]bool
	gate          sync.Mutex // a loop holds it from reading the hold through starting a job; the update, while it sets the hold and asks the job service again
}

// Holding says the projects start no new test: an update is due and only this daemon's tests run, or it runs.
func (u *Updater) Holding() bool { return u.hold.Load() }

// Guard is what a loop takes before it starts a test or updates a branch: it gives the release to call when it is done,
// or holding true (and nothing to release) when the projects are held. The hold is set only between two such starts, and
// the update asks the job service again after it, so a job a loop started is always seen.
func (u *Updater) Guard() (release func(), holding bool) {
	u.gate.Lock()
	if u.hold.Load() {
		u.gate.Unlock()
		return nil, true
	}
	return u.gate.Unlock, false
}

// Swapped says the program was replaced and the daemon must exit with RestartExit.
func (u *Updater) Swapped() bool { return u.swapped.Load() }

func (u *Updater) say(format string, a ...any) { u.Say(fmt.Sprintf("update: "+format, a...)) }

func why(text string) string {
	words := strings.Fields(text)
	out := strings.Join(words, " ")
	if len(out) > 300 {
		out = out[len(out)-300:]
	}
	return out
}

// Begin notes what runs now, keeping the last update time of the same code and the failures.
func (u *Updater) Begin(ctx context.Context) error {
	before := u.readRecord()
	first := u.Projects[0]
	if before.UpdatingTo != nil && !u.undoMove(ctx, before) { // a move cut short: the copy is put back and the move is tried again
		return fmt.Errorf("a move to %s was cut short and could not be undone; the record keeps updating_to and the next start tries again", str(before.UpdatingTo))
	}
	commit := u.head(ctx, first)
	rec := before
	rec.Commit, rec.UpdatingTo = commit, nil
	rec.Tag = ptr(u.currentTag(ctx, first))
	if before.Commit != commit {
		rec.UpdatedAt = nil
	}
	if rec.Package == nil {
		rec.Package = ptr(placedPackage(first.Checkout))
	}
	return u.writeRecord(rec)
}

// undoPending retries the undo of a move cut short while the record still says updating_to: it says whether it is
// still pending (the record and the note stay), and then the update looks at nothing else.
func (u *Updater) undoPending(ctx context.Context) bool {
	if u.readRecord().UpdatingTo == nil {
		return false
	}
	if err := u.Begin(ctx); err != nil {
		if !u.undoSaid {
			u.undoSaid = true
			u.say("%v", err)
		}
		return true
	}
	u.undoSaid = false
	return false
}

func (u *Updater) head(ctx context.Context, p Project) string {
	_, text := u.git(ctx, p.Checkout, "rev-parse", "HEAD")
	return text
}

func (u *Updater) git(ctx context.Context, dir string, args ...string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, u.Limits.Git)
	defer cancel()
	return u.Git(ctx, dir, args...)
}

func (u *Updater) run(ctx context.Context, limit time.Duration, dir string, argv ...string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return u.Exec(ctx, dir, argv...)
}

// currentTag is the project's newest release at its checkout's commit ("" for none).
func (u *Updater) currentTag(ctx context.Context, p Project) string {
	if p.Line == nil {
		return ""
	}
	_, text := u.git(ctx, p.Checkout, "tag", "--points-at", "HEAD")
	return p.Line.NewestTag(strings.Fields(text))
}
