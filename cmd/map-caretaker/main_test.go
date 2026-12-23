package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

const settingsText = `protected = ["quality-profile.md"]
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

// TestATrialRunsByHandThroughThePromptsAndTheSubmit is the trial's how-to as a test: the first pass's prompt, the second
// pass's prompt (which undoes a first pass that fails the judge), and a submit that commits locally and pushes nothing.
func TestATrialRunsByHandThroughThePromptsAndTheSubmit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the project's commands are shell scripts")
	}
	gitfixture.Isolate(t)
	root, tools := t.TempDir(), t.TempDir()
	write(t, root, "docs/map/README.md", "[a](a.md)\n")
	write(t, root, "docs/map/a.md", cardText)
	write(t, root, "docs/map/principles.md", "# Principles\n")
	write(t, root, "tools/limits.py", "LEASE_SECONDS = 1\n")
	write(t, root, "package/map-prompt.md", "# First pass\n\nCheck the card.\n\n## Cards\n")
	write(t, root, "package/invariant-prompt.md", "# Second pass\n\nJudge the list.\n\n## Cards\n")
	gitfixture.Git(t, root, "init", "-q", "-b", "main")
	gitfixture.Git(t, root, "add", ".")
	gitfixture.Git(t, root, "commit", "-qm", "base")
	script := func(name, text string) string {
		write(t, tools, name, "#!/bin/sh\n"+text)
		if err := os.Chmod(filepath.Join(tools, name), 0o755); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(tools, name)
	}
	count := script("count.sh", `for f in "$@"; do echo "$f $(wc -w < "$f") 100"; done`)
	mapCheck := script("map-check", `echo pending`)
	settings := filepath.Join(tools, "audit.toml")
	text := strings.NewReplacer(`"p.md"`, `"package/map-prompt.md"`, `"q.md"`, `"package/invariant-prompt.md"`, `"count"`, `"sh `+count+`"`,
		`command = "c"`, `command = "true"`).Replace(settingsText)
	if err := os.WriteFile(settings, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	common := []string{"--root", root, "--settings", settings, "--card", "a.md"}
	code, out, errs := call(t, "", append([]string{"prompt"}, common...)...)
	for _, want := range []string{"Body words now:", "docs/map/a.md (", " body words; the limit is 100)", "map-caretaker accept --settings " + settings + " --card a.md --report -", "<<'REPORT'"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("prompt: %d %q lacks %q (%s)", code, out, want, errs)
		}
	}
	if !strings.HasSuffix(out, "## Cards\ndocs/map/a.md\n") {
		t.Fatalf("the card is not last: %q", out[len(out)-60:])
	}
	// A first pass whose edit fails the judge (a never-line gone with no report line) is undone, and the second pass still gets its prompt.
	write(t, root, "docs/map/a.md", strings.Replace(cardText, "* Never start two copies of `LEASE_SECONDS`.\n", "", 1))
	final := filepath.Join(tools, "first.final.md")
	write(t, tools, "first.final.md", "docs/map/a.md: reviewed in full\n")
	// a run inside a branch review has these set: the trial must not read them
	for _, name := range []string{"REVIEW_HEAD", "REVIEW_BASE", "REVIEW_MODEL", "REVIEW_SECOND_FINAL"} {
		t.Setenv(name, "")
	}
	t.Setenv("REVIEW_FIRST_FINAL", final)
	t.Setenv("REVIEW_OUT", tools)
	code, out, errs = call(t, "", append([]string{"invariant-prompt", "--map-check", mapCheck}, common...)...)
	if code != 0 || !strings.HasPrefix(out, "# Second pass") || !strings.HasSuffix(out, "## Cards\ndocs/map/a.md\n\n"+cardText) {
		t.Fatalf("invariant-prompt: %d %q (%s)", code, out, errs)
	}
	if left := gitfixture.Git(t, root, "status", "--porcelain"); left != "" {
		t.Fatalf("the failed first pass was not undone:\n%s", left)
	}
	if _, err := os.Stat(filepath.Join(tools, "map-caretaker-state.json")); err != nil {
		t.Fatal(err)
	}
	// With nothing to judge it prints nothing; the submit then commits locally and says so in its result file.
	t.Setenv("REVIEW_SECOND_END", "skipped")
	script("map-check", `echo "not pending"`)
	if code, out, _ := call(t, "", append([]string{"invariant-prompt", "--map-check", mapCheck}, common...)...); code != 0 || out != "" {
		t.Fatalf("not pending: %d %q", code, out)
	}
	code, out, errs = call(t, "", append([]string{"submit", "--trial", "--base", "main", "--map-check", mapCheck}, common...)...)
	if code != 0 || !strings.Contains(out, "nothing pushed or opened") {
		t.Fatalf("submit: %d %q (%s)", code, out, errs)
	}
	got, err := mapcaretaker.ReadResult(filepath.Join(tools, "map-caretaker-result.json"))
	if err != nil || got.Status != mapcaretaker.StatusTrial || len(got.Reviewed) != 1 || got.Head == "" {
		t.Fatalf("result: %+v, %v", got, err)
	}
}
