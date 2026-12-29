package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/audit"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// auditTask is the task of the project's map caretaker schedule: its settings are the project's [[daemon.caretaker]] and its map
// audit settings file, read from the installed release.
func auditTask(login string, e daemon.Entry, facts queue.Facts, sc daemon.Schedule, store schedule.Store, folder string, clients githubClients, say func(string)) (*audit.Task, error) {
	a := facts.Audit
	if a == nil {
		return nil, fmt.Errorf("schedule %s: the map-caretaker task needs a [[daemon.caretaker]] table in the project's factory.toml", sc.Name)
	}
	file := filepath.Join(e.Checkout, a.Settings)
	settings, err := mapcaretaker.LoadSettings(file)
	if err != nil {
		return nil, fmt.Errorf("schedule %s: %w", sc.Name, err)
	}
	team, err := queue.LinearTeam(e.Checkout)
	if err != nil {
		return nil, fmt.Errorf("schedule %s: %w", sc.Name, err)
	}
	forge := auditForge{Read: clients.read, Write: clients.write, Prefix: settings.BranchPrefix, Target: facts.Target, Author: a.Author, Owner: facts.Owner, Say: say,
		Branches: daemon.LandedBranch{Pusher: clients.write, Work: e.Work}}
	cards := auditCards{Work: e.Work, Target: facts.Target, Settings: file}
	task := audit.New(sc.Name, sc.Days, store, e.LogPrefix, folder, filepath.Join(e.Dir, landing.AuditFolder), forge, cards, linearTracker(login, team, a.Labels, a.Priority))
	task.NoOKDays, task.Say = a.DaysWithoutOK, say
	if task.NoOKDays == 0 {
		task.NoOKDays = queue.DefaultDaysWithoutOK
	}
	return task, nil
}

// githubClients are the two clients of a project's repository: the daemon's own (comments, reads) and the one that may write contents.
type githubClients struct{ read, write *githubapp.Client }

// auditForge is audit.Forge over GitHub: the pull requests into the target, from this repository, whose branch starts with
// the audit's prefix and whose author is the audit's (a person's pull request that shares the prefix is none of its business).
type auditForge struct {
	Read, Write *githubapp.Client
	Prefix      string
	Target      string // the branch an audit's pull request is into
	Author      string // the login that opens them; empty where the audit does not land, and then any author is the project's own
	Owner       string
	Branches    daemon.LandedBranch
	Say         func(string)
}

var _ audit.Forge = auditForge{}

func (f auditForge) Pulls(ctx context.Context) ([]audit.Pull, error) {
	open, err := f.Read.OpenPulls(ctx)
	if err != nil {
		return nil, err
	}
	var found []audit.Pull
	for _, pr := range open {
		if !strings.HasPrefix(pr.Head.Ref, f.Prefix) || pr.Head.Repo.FullName != f.Read.Repo || pr.Base.Ref != f.Target ||
			f.Author != "" && pr.User.Login != f.Author {
			continue
		}
		one, err := f.Read.Pull(ctx, pr.Number) // the list does not say whether GitHub can merge it
		if err != nil {
			return nil, err
		}
		// Head, state and mergeability are of this one read: a push since the list must not be judged by the old head.
		if one.State != "open" {
			continue
		}
		if pr.Reviews, err = f.Read.PullReviews(ctx, pr.Number); err != nil { // only for its own: the list reads no other's
			return nil, err
		}
		if pr.Events, err = f.Read.PullEvents(ctx, pr.Number); err != nil {
			return nil, err
		}
		latest := queue.LatestReview(pr, f.Owner)
		found = append(found, audit.Pull{Number: pr.Number, Branch: pr.Head.Ref, Head: one.Head.SHA, Mergeable: one.Mergeable,
			EverAsked: queue.EverAskedChanges(pr, f.Owner), ChangesRequested: latest != nil && latest.State == "CHANGES_REQUESTED", Approved: latest != nil && latest.State == "APPROVED", Opened: pr.CreatedAt})
	}
	return found, nil
}

// Close closes the pull request, then comments and deletes its branch at its head. The close comes first so that a failed
// call is tried again with no second comment; a comment or a branch left behind is only said, since the pull request is
// closed and is not read again.
func (f auditForge) Close(ctx context.Context, p audit.Pull, comment string) error {
	if err := f.Read.ClosePull(ctx, p.Number); err != nil {
		return err
	}
	if err := f.Read.PostComment(ctx, p.Number, comment); err != nil {
		f.Say(fmt.Sprintf("map caretaker: PR #%d is closed but its comment could not be posted: %v", p.Number, err))
	}
	if err := f.Branches.Delete(ctx, p.Branch, p.Head); err != nil {
		f.Say(fmt.Sprintf("map caretaker: PR #%d is closed but its branch %s could not be deleted: %v", p.Number, p.Branch, err))
	}
	return nil
}

// The programs set-up installs in the box's program folder, which the daemon runs by bare name.
const (
	auditProgram    = "map-caretaker"
	mapCheckProgram = "map-check"
)

// auditCards chooses the next card with `map-caretaker next`, in a throwaway checkout of the target's head made from the
// daemon's clone, so the clone's own checkout is never touched.
type auditCards struct {
	Work, Target, Settings string
}

var _ audit.Cards = auditCards{}

func (c auditCards) Next(ctx context.Context, skip []string) (string, bool, error) {
	env := landing.Env{Git: landing.ExecGit, Settings: landing.Settings{Limits: landing.Limits{Git: 30}}}
	head, err := env.FetchTarget(ctx, c.Work, c.Target)
	if err != nil {
		return "", false, err
	}
	dir, err := os.MkdirTemp("", "map-caretaker-next-")
	if err != nil {
		return "", false, err
	}
	defer os.RemoveAll(dir)
	if code, text := landing.ExecGit(ctx, c.Work, "worktree", "add", "--detach", dir, head); code != 0 {
		return "", false, fmt.Errorf("git worktree add failed: %s", text)
	}
	defer landing.ExecGit(context.WithoutCancel(ctx), c.Work, "worktree", "remove", "--force", dir)
	out, err := command.Context(ctx, auditProgram, "next", "--settings", c.Settings, "--root", dir, "--map-check", mapCheckProgram, "--skip", strings.Join(skip, ",")).Output()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && exit.ExitCode() == 1: // its answer is no: no card is left
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("%s next failed: %w", auditProgram, err)
	}
	return strings.TrimSpace(string(out)), true, nil
}
