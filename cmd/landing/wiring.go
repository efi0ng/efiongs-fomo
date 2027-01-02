package main

import (
	"context"
	"reflect"
	"slices"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
)

// projectWiring is what a project's loop has built from its release copy: the scheduled tasks, the audit landing, the
// release lines and the caretaker, suite and bot settings they use. The copy moves with no restart, so the loop's
// Reload builds it again when the copy is at another commit or its facts differ.
type projectWiring struct {
	loop       *daemon.Loop
	review     *daemon.CardReview
	sched      *schedule.Scheduler // nil where the project has no schedule
	schedules  []daemon.Schedule   // its file's and its copy's, those that are off too
	store      landing.Cistore
	records    string
	e          daemon.Entry
	host       daemon.Host
	gh, pusher *githubapp.Client
	facts      queue.Facts
	settings   landing.Settings
	commit     string
}

// reload is the loop's Reload: it reads the copy and, when it changed, wires the project again. A failure leaves the old
// wiring whole, and the loop keeps its old facts and says why once.
func (w *projectWiring) reload() (queue.Facts, error) {
	facts, settings, err := loadProject(w.e.Checkout)
	if err != nil {
		return facts, err
	}
	commit := w.head()
	if commit == w.commit && reflect.DeepEqual(facts, w.facts) && reflect.DeepEqual(settings, w.settings) {
		return facts, nil
	}
	notes, err := w.apply(facts, settings)
	if err != nil {
		return queue.Facts{}, err
	}
	for _, line := range notes {
		w.loop.Say("note: " + line)
	}
	w.commit = commit
	return facts, nil
}

// head is the commit the copy is at; "" when git cannot say, which then never counts as a move on its own.
func (w *projectWiring) head() string { return copyHead(w.e.Checkout) }

// copyHead is the commit a release copy is at; "" when git cannot say.
func copyHead(checkout string) string {
	ctx, cancel := context.WithTimeout(context.Background(), daemon.CallLimit)
	defer cancel()
	if code, out := landing.ExecGit(ctx, checkout, "rev-parse", "HEAD"); code == 0 {
		return out
	}
	return ""
}

// apply builds the parts of the loop that come from facts and settings. All of it is built before any of it is used: a
// failure puts back what the loop had. It is called on the loop's own goroutine between passes' work, never by a job.
func (w *projectWiring) apply(facts queue.Facts, settings landing.Settings) (notes []string, err error) {
	loop := w.loop
	hooks, merger, audit := loop.Hooks, loop.Merger, w.review.Audit
	var sweeps []daemon.Schedule
	var tasks map[string]schedule.Task
	var on map[string]daemon.JobService
	if w.sched != nil {
		sweeps, tasks, on = w.sched.Sweeps, w.sched.Tasks, w.sched.On
	}
	listed := w.schedules
	var passing daemon.Passes
	if loop.Box != nil {
		passing = loop.Box.Passes
	}
	defer func() {
		if err != nil {
			if loop.Box != nil {
				loop.Box.Passes = passing
			}
			loop.Hooks, loop.Merger, w.review.Audit = hooks, merger, audit
			if w.sched != nil {
				w.sched.Sweeps, w.sched.Tasks, w.sched.On, w.schedules = sweeps, tasks, on, listed
			}
			return
		}
		w.facts, w.settings = facts, settings
		if w.commit == "" {
			w.commit = w.head()
		}
	}()
	loop.Hooks.Audit, loop.Hooks.CannotLand, loop.Hooks.Release, loop.Hooks.ServeRequest, loop.Hooks.FullRun, loop.Merger, w.review.Audit = nil, nil, nil, nil, nil, nil, nil
	if loop.Box != nil {
		loop.Box.Passes = nil // passes are noted only where a release line needs one
		if release.NeedsFullPass(facts.Releases) {
			log := passLog(w.e, w.host, facts.Target, settings, func(line string) { loop.Say(line) })
			log.Bot, log.Statuses = facts.Markers.LandingBot, func(ctx context.Context, sha string) ([]githubapp.Status, error) {
				ctx, cancel := context.WithTimeout(ctx, daemon.CallLimit)
				defer cancel()
				return w.gh.Statuses(ctx, sha)
			}
			loop.Box.Passes = log
		}
	}
	if w.sched != nil {
		w.schedules = boxSchedules(w.e, facts)
		e := w.e
		e.Schedule = slices.DeleteFunc(slices.Clone(w.schedules), func(s daemon.Schedule) bool { return s.Days == 0 })
		say := func(line string) { loop.Say(line) }
		found, err := scheduleTasks(w.host, e, facts, w.store, w.records, githubClients{read: w.gh, write: w.pusher}, say)
		if err != nil {
			return nil, err
		}
		holdAudits(found, loop.Box)
		w.sched.Sweeps, w.sched.Tasks, w.sched.On = e.Schedule, found, onBox(e, loop.Box, say)
		if err := landAudits(loop, w.review, e, facts, found, w.gh, w.pusher); err != nil {
			return nil, err
		}
	}
	if facts.Audit != nil && facts.Audit.Land && loop.Merger == nil {
		notes = append(notes, noAuditLands)
	}
	if len(facts.Releases) > 0 {
		setReleaseHooks(loop, w.e, w.host, facts, settings, w.pusher)
	}
	return notes, nil
}
