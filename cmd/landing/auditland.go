package main

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/audit"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// noAuditLands is the note for a project whose [[daemon.caretaker]] turns `land` on with no map-caretaker schedule in the daemon's
// file (or no [logstore], which a schedule needs): there is no audit pull request, so none lands.
var noAuditLands = fmt.Sprintf("[[daemon.caretaker]] land is on but the daemon's file has no schedule with the task %q: no audit lands", daemon.TaskAudit)

// landAudits lets the loop land the pull requests of the project's own map caretaker with no approval, inside the limits of
// daemon.AuditLanding, when the project's [[daemon.caretaker]] table turns `land` on. With it off, it only makes the card-review
// rule accept the audit's own recorded pull requests, which then land by the owner's approval. With no map-caretaker
// schedule there is no audit to land, so it does nothing: the builder notes it (a release that turns `land` on and adds
// the schedule is checked against the daemon's file before its set-up writes the schedule there).
func landAudits(loop *daemon.Loop, review *daemon.CardReview, e daemon.Entry, facts queue.Facts, tasks map[string]schedule.Task, read, write *githubapp.Client) error {
	a := facts.Audit
	if a == nil {
		return nil
	}
	var task *audit.Task
	for _, t := range tasks {
		if at, ok := t.(*audit.Task); ok {
			task = at
		}
	}
	if task == nil {
		return nil
	}
	settings, err := mapcaretaker.LoadSettings(filepath.Join(e.Checkout, a.Settings))
	if err != nil {
		return err
	}
	if a.Land {
		if err := checkAuditPrefix(settings.BranchPrefix); err != nil {
			return err
		}
	}
	hook := &daemon.AuditLanding{Records: task, GitHub: read, Settings: settings, Author: a.Author, Target: facts.Target,
		Tree: trialTree(e.Work, facts.Target), Now: func() time.Time { return loop.Now() }}
	if !a.Land { // the audit's pull requests keep their card lines and land by the owner's approval, as any other
		review.Audit = hook.Recognises
		return nil
	}
	loop.Hooks.Audit = hook.Check
	loop.Hooks.CannotLand = task.CannotLand
	loop.Merger = write
	return nil
}

// checkAuditPrefix refuses a branch prefix whose branches the landing queue would never take: it takes only wip/<plan>.
func checkAuditPrefix(prefix string) error {
	if _, ok := queue.PlanSlug(prefix + "2026-12-21"); !ok {
		return fmt.Errorf("the map caretaker's branch_prefix %q must make branches of the shape wip/<plan>, the only shape the landing queue takes", prefix)
	}
	return nil
}

// trialTree is the tree of the daemon's own merge of second into first, made in its clone: the pull request's commits and
// the target are fetched there first, so what the pull request says of itself is never the answer.
func trialTree(work, target string) func(ctx context.Context, number int, first, second string) (string, error) {
	env := landing.Env{Git: landing.ExecGit, Settings: landing.Settings{Limits: landing.Limits{Git: 30}}}
	return func(ctx context.Context, number int, first, second string) (string, error) {
		if _, err := env.FetchTarget(ctx, work, target); err != nil {
			return "", err
		}
		ref := fmt.Sprintf("+refs/pull/%d/head:refs/remotes/origin/pull/%d", number, number)
		fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if code, text := env.Git(fetchCtx, work, "fetch", "-q", "origin", ref); code != 0 {
			return "", fmt.Errorf("could not fetch the pull request: %s", text)
		}
		tree, conflicts, err := env.MergeTree(ctx, work, first, second)
		switch {
		case err != nil:
			return "", err
		case len(conflicts) > 0:
			return "", daemon.ErrTreeConflict
		}
		return tree, nil
	}
}
