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

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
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
release_tags = "v*"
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
soak_marker = "acme-soak"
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

// checkout makes a project's folder. pods gives it a box settings file and a pool file whose names begin with prefix; landing gives
// it the landing's tables.
func checkout(t *testing.T, prefix string, pods, landing bool) string {
	t.Helper()
	dir := t.TempDir()
	text := "dev_bot = \"" + prefix + "-eva[bot]\"\nlanding_bot = \"" + prefix + "-one[bot]\"\n"
	if pods {
		text += "[ci_box]\nsettings = \"tools/box.toml\"\n"
		write(t, filepath.Join(dir, "tools", "box.toml"), strings.ReplaceAll(boxtest.Text, "example-", prefix+"-"))
		write(t, filepath.Join(dir, "tools", "box", "pod-pool.toml"), fmt.Sprintf(`prefix = "%[1]s-review-"
max_pods = 9
lease_minutes = 15
idle_minutes = 5
backstop_minutes = 15
[dev]
name_prefix = "%[1]s-dev-"
keep_free = 2
cap_hours = 12
image = "example.invalid/image:1"
[landing]
reserve = 1
name_prefix = "%[1]s-ci-"
`, prefix))
	}
	text += planTOML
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
	gamma := checkout(t, "gamma", false, false)
	write(t, filepath.Join(gamma, "review.toml"), "[github]\nmarker = \"gamma-review\"\nlogins = [\"g-eva[bot]\", \"g-one[bot]\"]\n")
	text := entry("alpha", checkout(t, "alpha", true, true), true) + "identity = \"agent-one\"\n" +
		entry("beta", checkout(t, "beta", true, false), false) +
		entry("gamma", gamma, false)
	code, out, errs := run(t, text)
	if code != 0 || errs != "" {
		t.Fatalf("code %d, stderr %q", code, errs)
	}
	for _, want := range []string{
		"project alpha (example-org/alpha)", "landing: yes", "identity: agent-one", "identity: none", "reads: review marker acme-review",
		"reads: bots sessions acme-dev[bot], landing acme-landing[bot]",
		"reads: review pods begin alpha-review-", "reads: session pods begin alpha-dev-", "reads: landing pods begin alpha-ci-",
		"reads: trial review pods begin alpha-trialpods-", "reads: trial session pods begin alpha-trialdev-", "reads: trial landing pods begin alpha-trialci-",
		"project beta (example-org/beta)", "landing: no", "reads: bots sessions beta-eva[bot], landing beta-one[bot]", "reads: review marker none",
		"project gamma (example-org/gamma)", "reads: no pods", "reads: target branch main", "reads: review marker gamma-review",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
}

// Claim 1: each mistake is named, with the projects it is about.
func TestCheckNamesEachMistake(t *testing.T) {
	alpha := checkout(t, "alpha", true, false)
	text := entry("alpha", alpha, false) +
		entry("alpha", checkout(t, "other", false, false), false) + // the same name
		strings.Replace(entry("copy", checkout(t, "copy", false, false), false), "example-org/copy", "Example-Org/Alpha", 1) + // the same repository, in other case
		entry("again", alpha, false) + // the same checkout
		entry("missing", filepath.Join(t.TempDir(), "nowhere"), false) +
		entry("clash", checkout(t, "alpha-review", true, false), false) // pods begin "alpha-review-": the review pods of alpha begin "alpha-review-"
	code, _, errs := run(t, text)
	if code == 0 {
		t.Fatal("a file with mistakes was accepted")
	}
	for _, want := range []string{
		"project alpha is listed twice",
		"projects alpha and copy are both repository Example-Org/Alpha",
		"projects alpha and again are both checkout " + alpha,
		"project missing: the checkout ",
		"projects alpha and clash have pod names that begin one another: review pods begin alpha-review- and review pods begin alpha-review-review-",
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errs)
		}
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
	write(t, filepath.Join(logins, "monitor.json"), `{"user":"monitor","password":"value-marker-4"}`)
	write(t, filepath.Join(logins, "pod-pool.toml"), "[broker]\nurl = \"nats://127.0.0.1:4222\"\n")
	work := checkout(t, "alpha", true, false)
	text := fmt.Sprintf("secrets_files = [%q, %q, %q]\nbroker_login_folder = %q\nlogin_folder = %q\ndroplet = \"sample-ci\"\n[daily_limits]\nspend_usd = 12.5\n",
		good, secrets, filepath.Join(home, "absent.env"), logins, filepath.Join(home, "logins")) + entry("alpha", work, false)
	before := snapshot(t, home) + snapshot(t, work)
	code, out, errs := run(t, text)
	if code != 1 || !strings.Contains(errs, secrets+", line 2: not KEY=VALUE") {
		t.Fatalf("code %d; the secrets file's bad line is not named by file and line:\n%s", code, errs)
	}
	if strings.Contains(out+errs, "value-marker") {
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
	text := entry("alpha", checkout(t, "alpha", false, false), false)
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
