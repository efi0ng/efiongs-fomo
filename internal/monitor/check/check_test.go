package check

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

const planTOML = "[plan]\nworktrees = \"../trees\"\nbase = \"main\"\n"

// landingTOML is a project that lands through the Factory: its [landing] and [daemon] tables, valid as the landing reads them.
const landingTOML = `
[plan.pr]
draft_marker = "<!-- acme-submit: draft -->"

[landing]
start_script = "ci/start.sh"
scope_command = ["sh", "scope.sh"]
scope_user = "scoper"
floor_paths = ["rules/**"]
floor_tests = ["t/rules_test"]
card_paths = ["docs/map/*.md"]
deploy_key = "DEPLOYDIR/deploy"
deploy_key_proof = "DEPLOYDIR/deploy.proof"
bot_login = "acme-landing[bot]"
bot_name = "The Bot"
bot_email = "bot@example.invalid"
spend_key = "MAX_SPEND_USD"
spend_default = 0.67
spend_ceiling = 2.0
suite_spend = 0.5
cards = ["Card A"]

[landing.limits]
scope_seconds = 20
git_seconds = 20
clone_seconds = 20
command_seconds = 20
ready_seconds = 300
renting_seconds = 900
pod_cap_seconds = 3600
renew_seconds = 300
poll_seconds = 5
grace_seconds = 20
max_failed_starts = 5
removed_before_use = 2
min_free_cpus = 8
max_slowdown = 2

[daemon]
owner = "the-owner"
accept_label = "accept-flaky"
result_marker = "acme-landing"
review_marker = "acme-review"
head_result_marker = "acme-head-result"
session_bot = "acme-dev[bot]"
`

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestMain keeps every test off this computer's own box file.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "check")
	if err != nil {
		panic(err)
	}
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		os.Setenv(name, dir)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// checkout makes a project's folder; landing gives it the landing's tables. Its [ci_box] names a file that is not there: the
// Monitor reads no [ci_box].
func checkout(t *testing.T, prefix string, landing bool) string {
	t.Helper()
	dir := t.TempDir()
	text := "dev_bot = \"" + prefix + "-eva[bot]\"\nlanding_bot = \"" + prefix + "-one[bot]\"\n[ci_box]\nsettings = \"tools/gone.toml\"\n" + planTOML
	if landing {
		text += strings.ReplaceAll(landingTOML, "DEPLOYDIR", filepath.ToSlash(dir))
	}
	write(t, filepath.Join(dir, "factory.toml"), text)
	return dir
}

func entry(name, checkout string, landing bool) string {
	return fmt.Sprintf("[[project]]\nname = %q\nrepository = \"example-org/%s\"\ncheckout = %q\nlanding = %v\n", name, name, checkout, landing)
}

func run(t *testing.T, settingsText string) (code int, out, errs string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "monitor.toml")
	write(t, path, settingsText)
	var o, e bytes.Buffer
	code = Run(&o, &e, path, settings.Env{Home: t.TempDir()})
	return code, o.String(), e.String()
}

// Claim 1: a settings file with one landing project and two without is accepted, and says what is read for each.
func TestCheckAcceptsOneLandingProjectAndTwoWithout(t *testing.T) {
	gamma := checkout(t, "gamma", false)
	write(t, filepath.Join(gamma, "review.toml"), "[github]\nmarker = \"gamma-review\"\nlogins = [\"g-eva[bot]\", \"g-one[bot]\"]\n")
	text := entry("alpha", checkout(t, "alpha", true), true) + "identity = \"agent-one\"\n" +
		entry("beta", checkout(t, "beta", false), false) +
		entry("gamma", gamma, false)
	code, out, errs := run(t, text)
	if code != 0 || errs != "" {
		t.Fatalf("code %d, stderr %q", code, errs)
	}
	for _, want := range []string{
		"project alpha (example-org/alpha)", "landing: yes", "identity: agent-one", "identity: none", "reads: review marker acme-review",
		"reads: bots sessions acme-dev[bot], landing acme-landing[bot]",
		"box file: none",
		"project beta (example-org/beta)", "landing: no", "reads: bots sessions beta-eva[bot], landing beta-one[bot]", "reads: review marker none",
		"project gamma (example-org/gamma)", "reads: target branch main", "reads: review marker gamma-review",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
}

// Claim 1: each mistake is named, with the projects it is about.
func TestCheckNamesEachMistake(t *testing.T) {
	alpha := checkout(t, "alpha", false)
	text := entry("alpha", alpha, false) +
		entry("alpha", checkout(t, "other", false), false) + // the same name
		strings.Replace(entry("copy", checkout(t, "copy", false), false), "example-org/copy", "Example-Org/Alpha", 1) + // the same repository, in other case
		entry("again", alpha, false) + // the same checkout
		entry("missing", filepath.Join(t.TempDir(), "nowhere"), false)
	code, _, errs := run(t, text)
	if code == 0 {
		t.Fatal("a file with mistakes was accepted")
	}
	for _, want := range []string{
		"project alpha is listed twice",
		"projects alpha and copy are both repository Example-Org/Alpha",
		"projects alpha and again are both checkout " + alpha,
		"project missing: the checkout ",
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errs)
		}
	}
}

func TestCheckPrintsTheBoxFilesPodsOnceAndABoxFileItCannotReadIsAMistake(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, dir)
	}
	boxFile := filepath.Join(dir, "central.toml")
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	write(t, machine, "box_file = '"+boxFile+"'\n")
	text := entry("alpha", checkout(t, "alpha", false), false) + entry("beta", checkout(t, "beta", false), false)
	write(t, boxFile, boxtest.CentralText)
	code, out, errs := run(t, text)
	if code != 0 || errs != "" {
		t.Fatalf("code %d, stderr %q", code, errs)
	}
	for _, pod := range project.CentralPods(boxtest.Central(t)) {
		if line := fmt.Sprintf("box file: %s pods begin %s\n", pod.Kind, pod.Begin); strings.Count(out, line) != 1 {
			t.Errorf("not once: %q in\n%s", line, out)
		}
	}
	write(t, boxFile, "not a box file")
	if code, _, errs = run(t, text); code != 1 || !strings.Contains(errs, "mistake: the box file is not read: ") {
		t.Errorf("an unreadable box file: code %d, %q", code, errs)
	}
}

// snapshot is every folder under dir by name, and every file with its size, time and content. A folder's own time is left out:
// Windows can move it after the set-up's last write, with nothing written by the check.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			lines = append(lines, path+" folder")
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines = append(lines, fmt.Sprintf("%s %d %d %x", path, info.Size(), info.ModTime().UnixNano(), sha256.Sum256(body)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// Claim 3 and "writes nothing": no secret value, from a secrets file or the broker login, is in the output or in a refusal, and no file
// is made or changed.
func TestCheckPrintsNoSecretAndWritesNothing(t *testing.T) {
	home := t.TempDir()
	secrets := filepath.Join(home, "secrets.env")
	write(t, secrets, "API_KEY=value-marker-1\nthis line is value-marker-2\n")
	good := filepath.Join(home, "good.env")
	write(t, good, "API_KEY=value-marker-3\n")
	logins := filepath.Join(home, "broker")
	login, _ := pooltest.NewLogin("monitor")
	write(t, filepath.Join(logins, "monitor.json"), fmt.Sprintf(`{"user":"monitor","seed":%q}`, login.Seed))
	write(t, filepath.Join(logins, "pod-pool.toml"), "[broker]\nurl = \"nats://127.0.0.1:4222\"\n")
	work := checkout(t, "alpha", false)
	text := fmt.Sprintf("secrets_files = [%q, %q, %q]\nbroker_login_folder = %q\nlogin_folder = %q\ndroplet = \"sample-ci\"\n[daily_limits]\nspend_usd = 12.5\n",
		good, secrets, filepath.Join(home, "absent.env"), logins, filepath.Join(home, "logins")) + entry("alpha", work, false)
	before := snapshot(t, home) + snapshot(t, work)
	code, out, errs := run(t, text)
	if code != 1 || !strings.Contains(errs, secrets+", line 2: not KEY=VALUE") {
		t.Fatalf("code %d; the secrets file's bad line is not named by file and line:\n%s", code, errs)
	}
	if strings.Contains(out+errs, "value-marker") || strings.Contains(out+errs, login.Seed) {
		t.Errorf("a secret value is in the output:\n%s\n%s", out, errs)
	}
	for _, want := range []string{"droplet: sample-ci", "daily limits: spend $12.50, models not set", "a login and the broker's address are there", "absent.env is not there"} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
	if after := snapshot(t, home) + snapshot(t, work); after != before {
		t.Errorf("check changed files:\n%s\n---\n%s", before, after)
	}
}

// Claim 3: with none of the three keys, `monitor check` prints each Factory default with "(default)" and no mistake for a folder that is
// not there; a key the file gives is printed without it.
func TestCheckMarksEachDefaultPathAndNotAGivenOne(t *testing.T) {
	text := entry("alpha", checkout(t, "alpha", false), false)
	code, out, errs := run(t, text)
	if code != 0 || errs != "" {
		t.Fatalf("code %d, stderr %q", code, errs)
	}
	for _, prefix := range []string{"login folder: ", "secrets files: ", "broker login folder: "} {
		line := lineWith(out, prefix)
		if !strings.Contains(line, "(default)") {
			t.Errorf("%q is not marked: %q", prefix, line)
		}
	}
	given := filepath.ToSlash(t.TempDir())
	_, out, _ = run(t, "login_folder = \""+given+"\"\n"+text)
	if line := lineWith(out, "login folder: "); strings.Contains(line, "(default)") {
		t.Errorf("a given folder is marked: %q", line)
	}
}

func lineWith(out, prefix string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	return ""
}
