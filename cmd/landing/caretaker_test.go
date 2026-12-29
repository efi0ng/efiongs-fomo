package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

const caretakerFactory = `linear_team = "ACME"

[plan]
worktrees = "../trees"
base = "main"

[daemon]
owner = "o"

[[daemon.caretaker]]
name = "map"
settings = "caretaker.toml"
priority = "low"
land = true
author = "audit[bot]"
`

const caretakerSettings = `branch_prefix = "wip/map-caretaker-"
card_dir = "docs/map"
principles_card = "principles.md"
map_prompt = "p1.md"
invariant_prompt = "p2.md"
word_limit_command = "count"
checks = []
protected = ["quality-profile.md"]
`

func caretakerCopy(t *testing.T) gitfixture.Project {
	return gitfixture.New(t, map[string]string{"factory.toml": caretakerFactory, "caretaker.toml": caretakerSettings}, nil)
}

// recordedAll records every pull request as a run of card a.md, and serves its one commit and its one file.
type recordedAll struct{}

func (recordedAll) Recorded(context.Context, time.Time, string, int) (daemon.AuditRecord, daemon.Standing, error) {
	return daemon.AuditRecord{Head: "h1", Card: "a.md"}, daemon.AuditRecordedOK, nil
}
func (recordedAll) PullCommits(context.Context, int) ([]githubapp.Commit, error) {
	return []githubapp.Commit{{SHA: "h1"}}, nil
}
func (recordedAll) PullFiles(context.Context, int) ([]githubapp.PullFile, error) {
	return []githubapp.PullFile{{Name: "docs/map/a.md", Status: "modified"}}, nil
}
func (recordedAll) OnBranch(context.Context, string, string) (bool, error) { return true, nil }

func TestACardNewlyProtectedIsRefusedOnceTheEntrysCopyHasMoved(t *testing.T) {
	p := caretakerCopy(t)
	c := daemon.CaretakerEntry{Repo: "acme/cards", Checkout: p.Main, Dir: t.TempDir(), Work: p.Main, LogPrefix: "c", Kind: "c-cards", Days: 1}
	w, err := wireCaretaker(daemon.Host{}, c, &githubapp.Client{Repo: c.Repo}, landing.Cistore{}, nil, time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	broken := func() string {
		rules, err := w.Loop.Reload()
		if err != nil {
			t.Fatal(err)
		}
		limits := rules.Limits
		limits.Records, limits.GitHub = recordedAll{}, recordedAll{}
		var pr githubapp.Pull
		pr.Number, pr.Head.SHA, pr.Head.Ref, pr.User.Login = 5, "h1", "wip/map-caretaker-1", "audit[bot]"
		got, err := limits.Check(context.Background(), pr)
		if err != nil || !got.Recorded {
			t.Fatalf("%+v, %v", got, err)
		}
		return got.Broken
	}
	if why := broken(); why != "" {
		t.Fatalf("broken before the move: %s", why)
	}
	gitfixture.Write(t, p.Main, "caretaker.toml", strings.Replace(caretakerSettings, `"quality-profile.md"`, `"quality-profile.md", "a.md"`, 1))
	gitfixture.Git(t, p.Main, "commit", "-am", "protect a.md")
	if why := broken(); !strings.Contains(why, "protected") {
		t.Fatalf("after the move: %q, want the protected card refused", why)
	}
}

// The job of an entry is one of the daemon's own: while it runs the copy is not moved, and new starts are held.
func TestARunningCaretakerJobHoldsTheSelfUpdate(t *testing.T) {
	p := caretakerCopy(t)
	running := &jobList{jobs: []daemon.Job{{Kind: "c-cards", State: "running"}}}
	file := daemon.File{Path: filepath.Join(t.TempDir(), "d.toml")}
	file.Host = daemon.Host{Dir: t.TempDir(), Update: &daemon.Update{Release: t.TempDir()},
		Caretakers: []daemon.CaretakerEntry{{Repo: "acme/cards", Checkout: p.Main, Kind: "c-cards"}}}
	up := newUpdater(file, running, func(string) {})
	up.Newest = nil
	other := filepath.Join(p.Root, "other")
	gitfixture.Git(t, p.Root, "clone", p.Origin, other)
	gitfixture.Write(t, other, "new.txt", "newer\n")
	gitfixture.Git(t, other, "add", "-A")
	gitfixture.Git(t, other, "commit", "-m", "newer")
	gitfixture.Git(t, other, "push", "origin", "main")
	before := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	if _, err := up.Update(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if head := gitfixture.Git(t, p.Main, "rev-parse", "HEAD"); head != before || !up.Holding() {
		t.Fatalf("copy at %s (was %s), holding %v: the running job did not hold the update", head, before, up.Holding())
	}
}

type jobList struct{ jobs []daemon.Job }

func (j *jobList) Running(context.Context) ([]daemon.Job, error) { return j.jobs, nil }
