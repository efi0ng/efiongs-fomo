// Package selfupdate is how a landing daemon keeps its tooling current. A project's release copy follows the tip of the
// project's target branch, moved while no job runs and put back when the moved settings fail the daemon's check; the
// daemon's own program follows the Factory release the host's choice allows, and is swapped only after the new one has
// passed its own check. Every fact of a project (its target, its folders) is given; this package names none.
package selfupdate

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// RestartExit is the exit code of a daemon that swapped its program: it is non-zero because a service manager restarts
// a failed unit, not one that ended cleanly.
const RestartExit = 75

// LookEvery is how often the daemon looks for a newer tip of a project and for a newer Factory release. A merge the
// daemon settles itself asks for the project's look at once, and a test whose product box runs another release asks for
// the Factory's, so this is only the fallback.
const LookEvery = 20 * time.Minute

// Limits are the time each part of an update has; they sit outside the landing loop's own call limit.
type Limits struct{ Git, Install, Fill, Check, Setup time.Duration }

// DefaultLimits are the limits of a real daemon.
var DefaultLimits = Limits{Git: time.Minute, Install: 10 * time.Minute, Fill: 20 * time.Minute, Check: 3 * time.Minute, Setup: 25 * time.Minute}

// Project is what an update needs of a project: its release copy and the branch whose tip the copy follows.
type Project struct {
	Repo     string
	Checkout string
	Target   string
	// Current gives the target the project's copy names now, "" when it cannot say: the loop adopts a changed target, and
	// the update follows it. Target is the fallback.
	Current func() string
}

// target is the branch whose tip the project's copy follows now.
func (p Project) target() string {
	if p.Current != nil {
		if t := p.Current(); t != "" {
			return t
		}
	}
	return p.Target
}

// Updater updates one daemon. It is shared by every project's loop: Run is its hook, Holding says whether the
// projects start no new test.
type Updater struct {
	Dir    string // the daemon's folder: tools.json and update-failed.txt
	Daemon string // the daemon's file, which the new program checks
	// Program is the start path: the program the service manager starts, replaced by a copy. Empty on a box with no daemon
	// (a product box): no program is filled, checked or replaced, the job service is asked again right before the set-up,
	// and a failed set-up is run again on the release that was there.
	Program string
	Setup   []string
	// Newest is the highest Factory release this host's choice allows: the daemon installs only when it is newer than
	// the one it runs.
	Newest   func(ctx context.Context) (string, error)
	Projects []Project
	// Release is the folder that holds the Factory's release. The install runs there alone: a project's copy is only read.
	Release string
	Kinds   []string // the job kinds of this daemon's tests
	Jobs    interface {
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
	forced        atomic.Bool // a settled merge asked for the tips' look and no loop has served it yet
	wanted        atomic.Bool // a release look was asked for and no loop has made it yet
	fruitless     bool        // the last install failed in passing or placed nothing new: no look is brought forward
	said          bool
	undoing       bool // a move cut short is being undone: its tip may be checked out, so the hold stays
	undoSaid      bool
	tipAt, relAt  time.Time  // the last look at the projects' tips and at the Factory's release
	found         []move     // the projects whose target has a newer tip
	newer         string     // the newer Factory release, when it found one
	gate          sync.Mutex // a loop holds it from reading the hold through starting a job; the update, while it sets the hold and asks the job service again
}

// Holding says the projects start no new test: an update is due and only this daemon's tests run, or it runs.
func (u *Updater) Holding() bool { return u.hold.Load() }

// LookForRelease makes the look for a newer Factory release due at once; the next Update that can makes it. After an
// install that failed for a passing reason or placed nothing new it waits for the scheduled look, since each attempt
// holds the projects. While a release already found waits for jobs to end, the look waits too.
func (u *Updater) LookForRelease() { u.wanted.Store(true) }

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
	if before.UpdatingTo != nil { // a move cut short: the copy is put back, with no job running (one that survived the restart reads it), and the move is tried again
		if running, err := u.Jobs.Running(ctx); err != nil || len(running) > 0 {
			return fmt.Errorf("a move to %s was cut short and a job runs or the job service does not answer; the record keeps updating_to and the update puts the copy back when no job runs", short(str(before.UpdatingTo)))
		}
	}
	if before.UpdatingTo != nil && !u.undoMove(ctx, before) {
		return fmt.Errorf("a move to %s was cut short and could not be undone; the record keeps updating_to and the next start tries again", short(str(before.UpdatingTo)))
	}
	commit := u.firstHead(ctx)
	rec := before
	rec.Commit, rec.UpdatingTo = commit, nil
	if before.Commit != commit {
		rec.UpdatedAt = nil
	}
	if rec.Package == nil {
		rec.Package = ptr(u.placed())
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

// firstHead is the commit of the first project's copy, which the record holds; "" when the daemon has no project.
func (u *Updater) firstHead(ctx context.Context) string {
	if len(u.Projects) == 0 {
		return ""
	}
	return u.head(ctx, u.Projects[0])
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
