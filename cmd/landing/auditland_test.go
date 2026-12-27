package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	for prefix, ok := range map[string]bool{"wip/map-caretaker-": true, "map-caretaker/": false, "wip/map-caretaker/": false, "": false} {
		if err := checkAuditPrefix(prefix); (err == nil) != ok {
			t.Errorf("%q: %v", prefix, err)
		}
	}
}

// A project whose [[daemon.caretaker]] turns `land` on while the daemon's file has no map-caretaker schedule yet runs with a note
// and lands no audit: the self-update checks a release that adds both against the file its set-up has not yet rewritten.
func TestLandWithNoAuditScheduleRunsWithANoteAndLandsNoAudit(t *testing.T) {
	audit := "protected = [\"q.md\"]\nbranch_prefix = \"wip/map-caretaker-\"\ncard_dir = \"docs/map\"\nprinciples_card = \"principles.md\"\n" +
		"map_prompt = \"a\"\ninvariant_prompt = \"b\"\nword_limit_command = \"c\"\n[[checks]]\nname = \"map\"\ncommand = \"d\"\n"
	daemonTable := "\n[daemon]\nowner = \"the-owner\"\naccept_label = \"accept-flaky\"\nresult_marker = \"acme-landing\"\n" +
		"review_marker = \"acme-review\"\nhead_result_marker = \"acme-head-result\"\nsession_bot = \"acme-dev[bot]\"\n" +
		"\n[[daemon.caretaker]]\nname = \"map\"\nsettings = \"audit.toml\"\npriority = \"low\"\nauthor = \"audit[bot]\"\n"
	for name, c := range map[string]struct {
		land  string
		notes []string
	}{
		"land on":  {"land = true\n", []string{noAuditLands}},
		"land off": {"", nil},
	} {
		checkout := t.TempDir()
		keys := filepath.ToSlash(filepath.VolumeName(checkout)) + "/keys/"
		toml := "[plan]\nworktrees = \"../trees\"\nbase = \"main\"\n\n" + strings.ReplaceAll(landingTOML, `"/keys/`, `"`+keys) + daemonTable + c.land
		for file, text := range map[string]string{"factory.toml": toml, "audit.toml": audit} {
			if err := os.WriteFile(filepath.Join(checkout, file), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		e := daemon.Entry{Repo: "acme/widgets", Checkout: checkout, Dir: t.TempDir(), Work: t.TempDir(), JobKind: "w-test", LogPrefix: "w", Box: "example-product"}
		w, err := projectBuilder(nil, exampleBoxes(), time.Minute, nil)(context.Background(), daemon.Host{LogStore: &daemon.LogStore{}}, e)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(w.Notes, c.notes) || w.Loop.Merger != nil || w.Loop.Hooks.Audit != nil {
			t.Errorf("%s: notes %q, merger %v, audit hook set %v", name, w.Notes, w.Loop.Merger != nil, w.Loop.Hooks.Audit != nil)
		}
	}
	if !strings.Contains(noAuditLands, `no schedule with the task "map-caretaker": no audit lands`) {
		t.Errorf("the note says %q", noAuditLands)
	}
}
