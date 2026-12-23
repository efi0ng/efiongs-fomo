package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

// auditCards fetches the target, runs `map-caretaker next` in a detached checkout of its head and leaves no checkout behind,
// whether the program names a card, says none is left (exit 1) or fails.
func TestAuditCardsRunsNextInACheckoutOfTheFetchedHeadAndLeavesNoWorktree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake map-caretaker is a shell script")
	}
	p := gitfixture.New(t, map[string]string{"cards/a.md": "a\n"}, nil)
	other := filepath.Join(p.Root, "other")
	gitfixture.Git(t, p.Root, "clone", p.Origin, other)
	gitfixture.Write(t, other, "new.txt", "newer\n")
	gitfixture.Git(t, other, "add", "-A")
	gitfixture.Git(t, other, "commit", "-m", "newer")
	gitfixture.Git(t, other, "push", "origin", "main")
	head := gitfixture.Git(t, other, "rev-parse", "HEAD")

	record := filepath.Join(t.TempDir(), "record")
	script := func(body string) string {
		file := filepath.Join(t.TempDir(), "map-caretaker")
		text := "#!/bin/sh\necho \"$*\" > " + record + "\nwhile [ $# -gt 0 ]; do [ \"$1\" = --root ] && ls \"$2\" > " + record + ".ls && git -C \"$2\" rev-parse HEAD > " + record + ".head; shift; done\n" + body + "\n"
		if err := os.WriteFile(file, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		return file
	}
	cases := map[string]struct {
		body  string
		card  string
		found bool
		fails bool
	}{
		"a card":    {"echo b.md", "b.md", true, false},
		"none":      {"echo no card to audit; exit 1", "", false, false},
		"a failure": {"exit 2", "", false, true},
	}
	for name, c := range cases {
		t.Setenv("PATH", filepath.Dir(script(c.body))+string(os.PathListSeparator)+os.Getenv("PATH")) // the daemon runs the bare name
		cards := auditCards{Work: p.Main, Target: "main", Settings: "audit.toml"}
		card, found, err := cards.Next(context.Background(), []string{"x.md", "y.md"})
		if card != c.card || found != c.found || (err != nil) != c.fails {
			t.Errorf("%s: got %q, %v, %v", name, card, found, err)
		}
		args, _ := os.ReadFile(record)
		if !strings.Contains(string(args), "next --settings audit.toml --root ") || !strings.Contains(string(args), "--map-check map-check --skip x.md,y.md") {
			t.Errorf("%s: arguments %q", name, args)
		}
		if seen, _ := os.ReadFile(record + ".head"); strings.TrimSpace(string(seen)) != head {
			t.Errorf("%s: the checkout was at %q, want the fetched head %s", name, seen, head)
		}
		if ls, _ := os.ReadFile(record + ".ls"); !strings.Contains(string(ls), "new.txt") {
			t.Errorf("%s: the checkout held %q", name, ls)
		}
		if list := gitfixture.Git(t, p.Main, "worktree", "list"); strings.Count(list, "\n") != 0 {
			t.Errorf("%s: worktrees left behind:\n%s", name, list)
		}
	}
}
