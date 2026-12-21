package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const settingsText = `protected = ["quality-profile.md"]
branch_prefix = "map-audit/"
card_dir = "docs/map"
principles_card = "principles.md"
map_prompt = "p.md"
invariant_prompt = "q.md"
word_limit_command = "count"
[[checks]]
name = "n"
command = "c"
`

const cardText = "# A\n\n## Gotchas\n* Never start two copies of `LEASE_SECONDS`.\n* The poller is slow.\n"

func write(t *testing.T, root, name, text string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func call(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errs)
	return code, out.String(), errs.String()
}

func TestAcceptExitsWith0ForOk1ForFailuresAnd2WhenItCouldNotRun(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/map/a.md", cardText)
	write(t, root, "tools/limits.py", "LEASE_SECONDS = 1\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-qm", "base"}} {
		if out, err := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	settings := filepath.Join(t.TempDir(), "audit.toml")
	if err := os.WriteFile(settings, []byte(settingsText), 0o600); err != nil {
		t.Fatal(err)
	}
	accept := []string{"accept", "--root", root, "--settings", settings, "--card", "a.md", "--report", "-"}
	write(t, root, "docs/map/a.md", strings.Replace(cardText, "* Never start two copies of `LEASE_SECONDS`.\n", "", 1))
	code, out, _ := call(t, "", accept...)
	if code != 1 || !strings.Contains(out, "no report line declares it") || strings.Contains(out, "acceptance check: ok") {
		t.Fatalf("undeclared: %d %q", code, out)
	}
	report := `docs/map/a.md: removed - "Never start two copies" - tools/limits.py (LEASE_SECONDS)`
	if code, out, _ := call(t, report, accept...); code != 0 || out != "acceptance check: ok\n" {
		t.Fatalf("declared: %d %q", code, out)
	}
	t.Chdir(root) // a relative root reads the same files
	if code, out, _ := call(t, report, "accept", "--root", ".", "--settings", settings, "--card", "a.md", "--report", "-"); code != 0 || out != "acceptance check: ok\n" {
		t.Fatalf("relative root: %d %q", code, out)
	}
	if code, _, errs := call(t, report, "accept", "--root", t.TempDir(), "--settings", settings, "--card", "a.md", "--report", "-"); code != 2 || !strings.Contains(errs, "git diff failed") {
		t.Fatalf("no repository: %d %q", code, errs)
	}
}

func TestNextSkipsProtectedAndSkippedCards(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake map-check is a shell script")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "map-check")
	write(t, dir, "map-check", "#!/bin/sh\necho '[{\"name\":\"principles.md\"},{\"name\":\"quality-profile.md\"},{\"name\":\"a.md\"},{\"name\":\"b.md\"}]'\n")
	if err := os.Chmod(fake, 0o755); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(dir, "audit.toml")
	if err := os.WriteFile(settings, []byte(settingsText), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := call(t, "", "next", "--settings", settings, "--map-check", fake, "--skip", "a.md"); code != 0 || out != "b.md\n" {
		t.Fatalf("next: %d %q", code, out)
	}
	if code, out, _ := call(t, "", "next", "--settings", settings, "--map-check", fake, "--skip", "a.md,b.md"); code != 1 || out != "no card to audit\n" {
		t.Fatalf("none left: %d %q", code, out)
	}
}
