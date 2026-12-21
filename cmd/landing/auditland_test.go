package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// trialTree fetches the pull request and the target into the daemon's clone and gives the tree of its own merge: the
// tree GitHub's update merge makes when the two merge cleanly, and an error when they conflict.
func TestTrialTreeIsTheTreeOfTheDaemonsOwnMergeAndAConflictIsAnError(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"cards/a.md": "a\n", "cards/b.md": "b\n"}, nil)
	author := filepath.Join(p.Root, "author")
	gitfixture.Git(t, p.Root, "clone", p.Origin, author)
	gitfixture.Write(t, author, "cards/a.md", "a, audited\n")
	gitfixture.Git(t, author, "commit", "-am", "audit")
	first := gitfixture.Git(t, author, "rev-parse", "HEAD")
	gitfixture.Git(t, author, "push", "origin", "HEAD:refs/pull/1/head")

	gitfixture.Write(t, p.Main, "cards/b.md", "b, moved\n")
	gitfixture.Git(t, p.Main, "commit", "-am", "target moves")
	clean := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Git(t, p.Main, "push", "origin", "main")
	gitfixture.Git(t, author, "fetch", "origin")
	gitfixture.Git(t, author, "merge", "-q", "--no-edit", clean)
	want := gitfixture.Git(t, author, "rev-parse", "HEAD^{tree}")

	work := filepath.Join(p.Root, "work")
	gitfixture.Git(t, p.Root, "clone", p.Origin, work)
	tree := trialTree(work, "main")
	got, err := tree(context.Background(), 1, first, clean)
	if err != nil || got != want {
		t.Fatalf("tree %q, %v, want %q", got, err, want)
	}

	gitfixture.Write(t, p.Main, "cards/a.md", "a, changed on the target\n")
	gitfixture.Git(t, p.Main, "commit", "-am", "target edits the same card")
	clashing := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Git(t, p.Main, "push", "origin", "main")
	if _, err := tree(context.Background(), 1, first, clashing); !errors.Is(err, daemon.ErrTreeConflict) {
		t.Fatalf("a conflicting pair gave %v", err)
	}
}

func TestAnAuditBranchPrefixThatTheQueueWouldNeverTakeIsRefused(t *testing.T) {
	for prefix, ok := range map[string]bool{"wip/map-audit-": true, "map-audit/": false, "wip/map-audit/": false, "": false} {
		if err := checkAuditPrefix(prefix); (err == nil) != ok {
			t.Errorf("%q: %v", prefix, err)
		}
	}
}
