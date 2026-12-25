package main

import (
	"context"
	"reflect"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
)

// projectWiring is what a project's loop has built from its release copy: the scheduled tasks, the audit landing, the
// release lines and the caretaker, suite and bot settings they use. The copy moves with no restart, so the loop's
// Reload builds it again when the copy is at another commit or its facts differ.
type projectWiring struct {
	loop       *daemon.Loop
	review     *daemon.CardReview
	sched      *schedule.Scheduler // nil where the project has no schedule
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
// wiring whole, and the loop keeps its old facts and settings and says why once.
func (w *projectWiring) reload() (queue.Facts, landing.Settings, error) {
	facts, settings, err := loadProject(w.e.Checkout)
	if err != nil {
		return facts, settings, err
	}
	commit := w.head()
	if commit == w.commit && reflect.DeepEqual(facts, w.facts) && reflect.DeepEqual(settings, w.settings) {
		return facts, settings, nil
	}
	notes, err := w.apply(facts, settings)
	if err != nil {
		return queue.Facts{}, landing.Settings{}, err
	}
	for _, line := range notes {
		w.loop.Say("note: " + line)
	}
	w.commit = commit
	return facts, settings, nil
}

// head is the commit the copy is at; "" when git cannot say, which then never counts as a move on its own.
func (w *projectWiring) head() string {
	ctx, cancel := context.WithTimeout(context.Background(), daemon.CallLimit)
	defer cancel()
	if code, out := landing.ExecGit(ctx, w.e.Checkout, "rev-parse", "HEAD"); code == 0 {
		return out
	}
	return ""
}

// apply builds the parts of the loop that come from facts and settings. All of it is built before any of it is used: a
// failure puts back what the loop had. It is called on the loop's own goroutine between passes' work, never by a job.
func (w *projectWiring) apply(facts queue.Facts, settings landing.Settings) (notes []string, err error) {
	loop := w.loop
	hooks, merger, audit := loop.Hooks, loop.Merger, w.review.Audit
	var tasks map[string]schedule.Task
	if w.sched != nil {
		tasks = w.sched.Tasks
	}
	defer func() {
		if err != nil {
			loop.Hooks, loop.Merger, w.review.Audit = hooks, merger, audit
			if w.sched != nil {
				w.sched.Tasks = tasks
			}
			return
		}
		w.facts, w.settings = facts, settings
		if w.commit == "" {
			w.commit = w.head()
		}
	}()
	loop.Hooks.Audit, loop.Hooks.CannotLand, loop.Hooks.Release, loop.Hooks.ServeRequest, loop.Merger, w.review.Audit = nil, nil, nil, nil, nil, nil
	if w.sched != nil {
		found, err := scheduleTasks(w.e, facts, w.store, w.records, githubClients{read: w.gh, write: w.pusher}, func(line string) { loop.Say(line) })
		if err != nil {
			return nil, err
		}
		w.sched.Tasks = found
		if err := landAudits(loop, w.review, w.e, facts, found, w.gh, w.pusher); err != nil {
			return nil, err
		}
	}
	if facts.Audit != nil && facts.Audit.Land && loop.Merger == nil {
		notes = append(notes, noAuditLands)
	}
	if settings.ReleaseTags != "" {
		notes = append(notes, releaseTagsIgnored)
	}
	if len(facts.Releases) > 0 {
		setReleaseHooks(loop, w.e, w.host, facts, settings, w.pusher)
	}
	return notes, nil
}
