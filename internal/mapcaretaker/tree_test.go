package mapcaretaker

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var settings = Settings{CardDir: "docs/map", Protected: []string{"quality-profile.md"}, PrinciplesCard: "principles.md"}

func modified(paths ...string) string {
	return modifiedModes("100644", "100644", paths...)
}

func modifiedModes(old, new string, paths ...string) string {
	var raw string
	for _, p := range paths {
		raw += ":" + old + " " + new + " 1111111 2222222 M\x00" + p + "\x00"
	}
	return raw
}

func TestGuard(t *testing.T) {
	const (
		index = "docs/map/README.md"
		a     = "docs/map/a.md"
		split = "docs/map/e.md"
	)
	files := map[string]string{index: "| E | [e](e.md) |", a: "see [e](e.md)"}
	cases := []struct {
		name, raw, untracked, want string
		files                      map[string]string
		card                       string
	}{
		{"the named card alone", modified(a), "", "", files, "a.md"},
		{"a split, linked from the index and the card", modified(a, index), split + "\x00", "", files, "a.md"},
		{"delete and add (a rename)", ":100644 000000 1111111 0000000 D\x00" + a + "\x00:000000 100644 0000000 2222222 A\x00docs/map/z.md\x00", "", "is not a plain modification", files, "a.md"},
		{"a deleted card", ":100644 000000 1111111 0000000 D\x00" + a + "\x00", "", "is not a plain modification", files, "a.md"},
		{"a file that is no card", modified(a, "tools/x.go"), "", "tools/x.go is not the named card", files, "a.md"},
		{"another card", modified(a, "docs/map/b.md"), "", "docs/map/b.md is not the named card", files, "a.md"},
		{"the principles card", modified(a, "docs/map/principles.md"), "", "docs/map/principles.md is not the named card", files, "a.md"},
		{"a mode change", modifiedModes("100644", "100755", a), "", "100644 -> 100755", files, "a.md"},
		{"the named card is protected", modified("docs/map/quality-profile.md"), "", "is a protected card", files, "quality-profile.md"},
		{"a new card not linked from the index", modified(a), split + "\x00", "is not linked from the index", map[string]string{a: "see [e](e.md)"}, "a.md"},
		{"a new card the card does not point to", modified(a, index), split + "\x00", "is not pointed to from the named card", map[string]string{index: "[e](e.md)"}, "a.md"},
		{"the index changed without a new card", modified(a, index), "", "changed without a new card", files, "a.md"},
		{"a new card in a subfolder", modified(a), "docs/map/sub/e.md\x00", "untracked file docs/map/sub/e.md", files, "a.md"},
		{"the index as a new file", modified(a), index + "\x00", "untracked file " + index, files, "a.md"},
		{"two new cards", modified(a, index), split + "\x00docs/map/f.md\x00", "a split adds one new card", map[string]string{index: "[e](e.md) [f](f.md)", a: "[e](e.md) [f](f.md)"}, "a.md"},
		{"a new card with a protected card's name", modified(a, index), "docs/map/principles.md\x00", "untracked file docs/map/principles.md", files, "a.md"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := strings.Join(Guard(c.raw, c.untracked, settings, c.card, func(p string) string { return c.files[p] }), "; ")
			if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
				t.Fatalf("guard: %q, want %q", got, c.want)
			}
		})
	}
}

func TestNextNeverOffersAProtectedCardOrASkippedOne(t *testing.T) {
	queue := []string{"principles.md", "quality-profile.md", "a.md", "b.md", "c.md"}
	if got, _ := Next(queue, settings, []string{"a.md"}); got != "b.md" {
		t.Fatalf("next: %q", got)
	}
	if got, ok := Next(queue[:2], settings, nil); ok {
		t.Fatalf("a queue of protected cards offered %q", got)
	}
}

// clone is a repository with one commit holding the index, two cards and a code file.
func clone(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("docs/map/README.md", "[a](a.md)\n")
	put("docs/map/a.md", oldCard)
	put("docs/map/principles.md", "# Principles\n")
	put("tools/limits.py", places["tools/limits.py"])
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-qm", "base"}} {
		out, err := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return root
}

func edit(t *testing.T, root, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func status(t *testing.T, root string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", root, "status", "--porcelain").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestSettleRestoresAFailedCardAndItsSplitAndKeepsAnAcceptedOne(t *testing.T) {
	root := clone(t)
	split := strings.Replace(oldCard, "* The lease lasts 1800 seconds.\n", "* The lease lasts: see [e](e.md).\n", 1)
	edit(t, root, "docs/map/a.md", split)
	edit(t, root, "docs/map/README.md", "[a](a.md) [e](e.md)\n")
	edit(t, root, "docs/map/e.md", "# E\n\nThe lease lasts 1800 seconds.\n")
	// The never-line vanished without a report line: the card fails and the split goes with it.
	failing := strings.Replace(split, "* Never start two copies of `LEASE_SECONDS`.\n", "", 1)
	edit(t, root, "docs/map/a.md", failing)
	got, err := Settle(root, settings, "a.md", "")
	if err != nil || len(got.Failures) == 0 || len(got.Stop) != 0 {
		t.Fatalf("settle: %+v, %v", got, err)
	}
	if left := status(t, root); left != "" {
		t.Fatalf("a failed card and its split should leave the tree as it was:\n%s", left)
	}
	// The same edit with its report line is accepted and kept.
	edit(t, root, "docs/map/a.md", strings.Replace(oldCard, "* Never start two copies of `LEASE_SECONDS`.\n", "", 1))
	report := `docs/map/a.md: removed - "Never start two copies" - tools/limits.py (LEASE_SECONDS)` + "\n"
	got, err = Settle(root, settings, "a.md", report)
	if err != nil || !got.Ok() || !strings.Contains(status(t, root), "docs/map/a.md") {
		t.Fatalf("settle kept: %+v, %v\n%s", got, err, status(t, root))
	}
}

func TestAStopRestoresNothingAndAProtectedCardIsNeverChanged(t *testing.T) {
	root := clone(t)
	edit(t, root, "docs/map/principles.md", "# Changed\n")
	edit(t, root, "docs/map/a.md", strings.Replace(oldCard, "hourly", "daily", 1))
	got, err := Settle(root, settings, "a.md", "")
	if err != nil || len(got.Stop) == 0 || !strings.Contains(got.Stop[0], "docs/map/principles.md is not the named card") {
		t.Fatalf("a changed protected card: %+v, %v", got, err)
	}
	if !strings.Contains(status(t, root), "principles.md") {
		t.Fatal("a stop restored the tree")
	}
}

func TestAGitFailureStopsTheAuditAndIsNeverAnEmptyDiff(t *testing.T) {
	if _, err := Verify(t.TempDir(), settings, "a.md", ""); err == nil || !strings.Contains(err.Error(), "git diff failed") {
		t.Fatalf("a folder with no repository: %v", err)
	}
}

func TestSettingsAreReadStrictly(t *testing.T) {
	file := filepath.Join(t.TempDir(), "audit.toml")
	good := `protected = ["quality-profile.md"]
branch_prefix = "map-caretaker/"
card_dir = "docs/map"
principles_card = "principles.md"
map_prompt = "p.md"
invariant_prompt = "q.md"
word_limit_command = "count"
[[checks]]
name = "n"
command = "c"
`
	for text, want := range map[string]string{good: "", good + "extra = 1\n": "unknown key", strings.Replace(good, `"docs/map"`, `"../x"`, 1): "card_dir",
		strings.Replace(good, `"principles.md"`, `"a/b.md"`, 1):                                                     "not a card file name",
		strings.Replace(good, "principles_card = \"principles.md\"\n", "", 1):                                       "principles_card or principles_file",
		strings.Replace(good, `principles_card = "principles.md"`, `principles_file = "docs/map/principles.md"`, 1): "",
		strings.Replace(good, `principles_card`, `principles_path`, 1):                                              "unknown key"} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := LoadSettings(file)
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Fatalf("settings %q: %v, want %q", want, err, want)
		}
		if err == nil && (!s.IsProtected("principles.md") || !s.IsProtected("quality-profile.md") || s.IsProtected("a.md")) {
			t.Fatalf("protected: %+v", s)
		}
	}
}

func TestASplitMustChangeTheIndexForItsNewCard(t *testing.T) {
	raw := ":100644 100644 1111111 0000000 M\x00docs/map/a.md\x00"
	read := func(string) string { return "[Details](d.md)\n" }
	s := Settings{CardDir: "docs/map"}
	if got := Guard(raw, "docs/map/d.md\x00", s, "a.md", read); len(got) == 0 {
		t.Fatal("a split with no index change was accepted")
	}
	both := raw + ":100644 100644 1111111 0000000 M\x00" + s.IndexPath() + "\x00"
	if got := Guard(both, "docs/map/d.md\x00", s, "a.md", read); len(got) != 0 {
		t.Fatalf("a split with its index line was stopped: %v", got)
	}
}

func TestASplitsIndexEditIsOneAddedEntry(t *testing.T) {
	for name, c := range map[string]struct{ diff, want string }{
		"a new line":       {"+[d](d.md)\n", ""},
		"a link added":     {"-[a](a.md)\n+[a](a.md) [d](d.md)\n", ""},
		"two new lines":    {"+[d](d.md)\n+[e](e.md)\n", "added"},
		"another line cut": {"-[b](b.md)\n+[d](d.md)\n", "lost the line"},
		"an entry dropped": {"-[b](b.md)\n", "removed"},
	} {
		if got := indexEditWhy(c.diff); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestASplitsIndexEditCannotAlterTwoExistingEntries(t *testing.T) {
	diff := "-[a](a.md)\n-[b](b.md)\n+[a](a.md) - changed\n+[b](b.md) - changed\n"
	if indexEditWhy(diff) == "" {
		t.Fatal("two existing index entries were edited along with the split")
	}
}
