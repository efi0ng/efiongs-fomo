package main

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// caretakerClient is what a caretaker entry asks of its repository: the loop's calls and the scheduled task's, all as the
// landing App.
func caretakerClient(c daemon.CaretakerEntry) *githubapp.Client {
	return &githubapp.Client{ClientID: c.ClientID, KeyFile: c.KeyFile, Repo: c.Repo, Permissions: githubapp.ContentsWrite, Limit: daemon.CallLimit}
}

// caretakerBuilder makes a [[caretaker]] entry's loop from its entry and the repository's factory.toml.
func caretakerBuilder(service daemon.JobService, every time.Duration, up *selfupdate.Updater) daemon.CaretakerBuilder {
	return func(_ context.Context, host daemon.Host, c daemon.CaretakerEntry) (daemon.CaretakerWiring, error) {
		gh := caretakerClient(c)
		store := landing.Cistore{Program: host.LogStore.Program, Config: host.LogStore.Config, Secrets: host.LogStore.Secrets, Run: landing.ExecRunner}
		return wireCaretaker(host, c, gh, store, service, every, up)
	}
}

// caretakerWiring is what an entry's loop has built from its copy, built again when the copy is at another commit or its
// facts differ (as projectWiring is for a project).
type caretakerWiring struct {
	c      daemon.CaretakerEntry
	host   daemon.Host
	gh     *githubapp.Client
	loop   *daemon.CaretakerLoop
	sched  *schedule.Scheduler
	store  schedule.Store
	facts  queue.Facts
	commit string
	rules  daemon.CaretakerRules
	notes  []string
}

func wireCaretaker(host daemon.Host, c daemon.CaretakerEntry, gh *githubapp.Client, store schedule.Store, service daemon.JobService, every time.Duration, up *selfupdate.Updater) (daemon.CaretakerWiring, error) {
	loop := daemon.NewCaretakerLoop(c.Repo, gh, every)
	w := &caretakerWiring{c: c, host: host, gh: gh, loop: loop, store: store}
	w.sched = schedule.New(nil, c.LogPrefix, filepath.Join(c.Dir, daemon.SweepRecords), store, service)
	w.sched.Now, w.sched.Say = func() time.Time { return loop.Now() }, func(line string) { loop.Say(line) }
	if up != nil {
		loop.Update, loop.Holding, w.sched.Hold = up.Update, up.Holding, up.Guard
	}
	loop.Sweeps, loop.Reload = w.sched.Tick, w.reload
	rules, err := w.reload()
	if err != nil {
		return daemon.CaretakerWiring{}, err
	}
	loop.Rules = rules
	verify := func(ctx context.Context) error {
		if _, err := gh.BotLogin(ctx); err != nil {
			return err
		}
		_, err := gh.Token(ctx)
		return err
	}
	return daemon.CaretakerWiring{Loop: loop, Verify: verify, Schedules: w.sched.Status, Notes: w.notes}, nil
}

// reload gives the rules of the copy as it is now. A failure leaves the old wiring whole.
func (w *caretakerWiring) reload() (daemon.CaretakerRules, error) {
	facts, err := queue.LoadCaretakerFacts(w.c.Checkout)
	if err != nil {
		return daemon.CaretakerRules{}, err
	}
	commit := copyHead(w.c.Checkout)
	if w.rules.Target != "" && commit == w.commit && reflect.DeepEqual(facts, w.facts) {
		return w.rules, nil
	}
	a := facts.Audit
	if a == nil {
		return daemon.CaretakerRules{}, fmt.Errorf("%s has no [[daemon.caretaker]]", filepath.Join(w.c.Checkout, "factory.toml"))
	}
	settings, err := mapcaretaker.LoadSettings(filepath.Join(w.c.Checkout, a.Settings))
	if err != nil {
		return daemon.CaretakerRules{}, err
	}
	e := w.c.Entry()
	say := func(line string) { w.loop.Say(line) }
	task, err := auditTask(loginFolder(w.host, e), e, facts, e.Schedule[0], w.store, w.sched.Folder, githubClients{read: w.gh, write: w.gh}, say)
	if err != nil {
		return daemon.CaretakerRules{}, err
	}
	task.Suffix = " (" + w.c.Name() + ")"
	rules := daemon.CaretakerRules{Target: facts.Target, Owner: facts.Owner, Prefix: settings.BranchPrefix}
	var notes []string
	switch {
	case w.c.Days == 0:
		notes = append(notes, "days is 0: the map caretaker is off, so no card runs and no pull request is approved")
	case !a.Land:
		notes = append(notes, "[[daemon.caretaker]] land is off: the daemon approves no pull request")
	default:
		rules.Limits = &daemon.AuditLanding{Records: task, GitHub: w.gh, Settings: settings, Author: a.Author, Target: facts.Target,
			Now: func() time.Time { return w.loop.Now() }}
		rules.CannotLand = task.CannotLand
	}
	w.sched.Sweeps, w.sched.Tasks = e.Schedule, map[string]schedule.Task{e.Schedule[0].Name: task}
	if w.rules.Target != "" {
		for _, line := range notes {
			w.loop.Say("note: " + line)
		}
	}
	w.facts, w.commit, w.rules, w.notes = facts, commit, rules, notes
	return rules, nil
}

// caretakerTarget is the target branch the entry's copy names now, "" when it cannot be read.
func caretakerTarget(checkout string) string {
	facts, err := queue.LoadCaretakerFacts(checkout)
	if err != nil {
		return ""
	}
	return facts.Target
}
