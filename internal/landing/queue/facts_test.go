package queue

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

const projectTOML = `[plan]
worktrees = "../trees"
base = "main"

[plan.pr]
draft_marker = "<!-- acme-submit: draft -->"

[landing]
start_script = "ci/start.sh"
scope_command = ["sh", "scope.sh"]
scope_user = "scoper"
floor_paths = ["rules/**"]
floor_tests = ["t/rules_test"]
card_paths = ["docs/map/*.md"]
deploy_key = "/keys/deploy"
deploy_key_proof = "/keys/deploy.proof"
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
`

const daemonTOML = `
[daemon]
owner = "the-owner"
accept_label = "accept-flaky"
result_marker = "acme-landing"
review_marker = "acme-review"
head_result_marker = "acme-head-result"
session_bot = "acme-dev[bot]"
`

func project(t *testing.T, text string) string {
	t.Helper()
	folder := t.TempDir()
	// A key path is absolute on every system: on Windows "/keys/x" has no drive, so it takes the temp folder's.
	text = strings.ReplaceAll(text, `"/keys/`, `"`+filepath.ToSlash(filepath.VolumeName(folder))+`/keys/`)
	if err := os.WriteFile(filepath.Join(folder, "factory.toml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return folder
}

func TestTheDaemonTableHoldsOnlyNewFactsAndTheRestComesFromThePlanAndLandingTables(t *testing.T) {
	folder := project(t, projectTOML+daemonTOML)
	facts, err := LoadFacts(folder)
	if err != nil {
		t.Fatal(err)
	}
	want := Facts{Target: "main", DraftMarker: "<!-- acme-submit: draft -->", Owner: "the-owner", AcceptLabel: "accept-flaky",
		Markers: Markers{Result: "acme-landing", Review: "acme-review", HeadResult: "acme-head-result", LandingBot: "acme-landing[bot]", SessionBot: "acme-dev[bot]"}}
	if !reflect.DeepEqual(facts, want) {
		t.Fatalf("facts %+v, want %+v", facts, want)
	}
	// The other tools read the same file and ignore the table; a project without it loads for them as before.
	for name, text := range map[string]string{"with": projectTOML + daemonTOML, "without": projectTOML} {
		folder := project(t, text)
		if _, err := planconf.Load(folder); err != nil {
			t.Errorf("%s the table, plan: %v", name, err)
		}
		if _, err := landing.Load(folder); err != nil {
			t.Errorf("%s the table, landing: %v", name, err)
		}
	}
}

func TestTheDaemonTableRefusesUnknownMissingAndEmptyKeysByName(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"no table", projectTOML, "has no [daemon] table"},
		{"an unknown key", projectTOML + daemonTOML + "target = \"main\"\n", "[daemon] has an unknown key daemon.target"},
		{"a missing key", projectTOML + strings.Replace(daemonTOML, "result_marker = \"acme-landing\"\n", "", 1), "[daemon] result_marker is missing"},
		{"an empty key", projectTOML + strings.Replace(daemonTOML, "owner = \"the-owner\"", "owner = \" \"", 1), "[daemon] owner is empty"},
	}
	for _, tc := range cases {
		if _, err := LoadDaemon(project(t, tc.text)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want it to say %q", tc.name, err, tc.want)
		}
	}
}

func TestTheOldSoakMarkerKeyIsAcceptedAndIgnored(t *testing.T) {
	want, err := LoadDaemon(project(t, projectTOML+daemonTOML))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"soak_marker = \"acme-soak\"\n", "soak_marker = \"\"\n"} {
		if got, err := LoadDaemon(project(t, projectTOML+daemonTOML+line)); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v %v, want %+v", line, got, err, want)
		}
	}
	if _, err := LoadDaemon(project(t, projectTOML+daemonTOML+"soak_markers = \"x\"\n")); err == nil || !strings.Contains(err.Error(), "unknown key daemon.soak_markers") {
		t.Errorf("a misspelt key: %v", err)
	}
}

const releaseTOML = `
[[daemon.release]]
name = "tools"
prefix = "tools-v"
changes = "tools/changes"
changelog = "tools/CHANGELOG.md"
touched_by = "tools/"
when = "landing"

[[daemon.release]]
name = "shipped"
prefix = "v"
changes = "changes"
changelog = "CHANGELOG.md"
touched_by = "src/"
when = "request"
`

func TestTheDaemonTableTakesReleaseLinesOrNone(t *testing.T) {
	facts, err := LoadFacts(project(t, projectTOML+daemonTOML+releaseTOML))
	if err != nil {
		t.Fatal(err)
	}
	if len(facts.Releases) != 2 || facts.Releases[0].Name != "tools" || facts.Releases[1].When != "request" {
		t.Fatalf("release lines %+v", facts.Releases)
	}
	if facts, err = LoadFacts(project(t, projectTOML+daemonTOML)); err != nil || len(facts.Releases) != 0 {
		t.Fatalf("no lines: %+v, %v", facts.Releases, err)
	}
}

func TestReleaseLinesRefuseWhatCannotWorkByName(t *testing.T) {
	cases := map[string]struct{ from, to, want string }{
		"an unknown key":  {`when = "landing"`, "when = \"landing\"\nbranch = \"x\"", "[daemon] has an unknown key daemon.release.branch"},
		"a missing key":   {"changelog = \"tools/CHANGELOG.md\"\n", "", "tools: changelog is missing or empty"},
		"a wrong when":    {`when = "landing"`, `when = "daily"`, "when must be"},
		"a repeated name": {`name = "shipped"`, `name = "tools"`, "used by another line"},
		"an outside path": {`changes = "tools/changes"`, `changes = "../changes"`, "clean path"},
	}
	for name, tc := range cases {
		text := projectTOML + daemonTOML + strings.Replace(releaseTOML, tc.from, tc.to, 1)
		if _, err := LoadDaemon(project(t, text)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want it to say %q", name, err, tc.want)
		}
	}
	twice := projectTOML + daemonTOML + strings.Replace(releaseTOML, `when = "landing"`, `when = "request"`, 1)
	if _, err := LoadDaemon(project(t, twice)); err == nil || !strings.Contains(err.Error(), "at most one line") {
		t.Errorf("two request lines: %v", err)
	}
}

func TestTheSuiteTableIsOptionalTakesNoLabelAndIsRefusedByName(t *testing.T) {
	facts, err := LoadFacts(project(t, projectTOML+daemonTOML+"\n[daemon.suite]\nhour = 3\nlabels = [\"Bug\", \"escaped\"]\npriority = \"urgent\"\n"))
	if err != nil || facts.Suite == nil || !reflect.DeepEqual(*facts.Suite, Suite{Hour: 3, Labels: []string{"Bug", "escaped"}, Priority: "urgent"}) {
		t.Fatalf("a suite table: %+v, %v", facts.Suite, err)
	}
	if facts, err = LoadFacts(project(t, projectTOML+daemonTOML+"\n[daemon.suite]\nhour = 0\npriority = \"None\"\n")); err != nil || facts.Suite == nil || len(facts.Suite.Labels) != 0 {
		t.Fatalf("a project with no label: %+v, %v", facts.Suite, err)
	}
	if facts, err = LoadFacts(project(t, projectTOML+daemonTOML)); err != nil || facts.Suite != nil {
		t.Fatalf("no table: %+v, %v", facts.Suite, err)
	}
	for name, c := range map[string]struct{ table, want string }{
		"no hour":     {"priority = \"high\"\n", "[daemon.suite] hour is missing"},
		"no priority": {"hour = 3\n", "[daemon.suite] priority is missing"},
		"a late hour": {"hour = 24\npriority = \"high\"\n", "hour is 24"},
		"a bad level": {"hour = 3\npriority = \"loud\"\n", `priority "loud"`},
		"unknown key": {"hour = 3\npriority = \"high\"\nlabel = \"x\"\n", "unknown key daemon.suite.label"},
	} {
		if _, err := LoadDaemon(project(t, projectTOML+daemonTOML+"\n[daemon.suite]\n"+c.table)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want it to say %q", name, err, c.want)
		}
	}
}

func TestTheCaretakerListIsOptionalAndARefusedOneIsNamed(t *testing.T) {
	facts, err := LoadFacts(project(t, projectTOML+daemonTOML+"\n[[daemon.caretaker]]\nname = \"map\"\nsettings = \"docs/caretaker.toml\"\nlabels = [\"map\"]\npriority = \"low\"\ndays_without_ok = 5\n"))
	if err != nil || facts.Audit == nil || !reflect.DeepEqual(*facts.Audit, Audit{Settings: "docs/caretaker.toml", Labels: []string{"map"}, Priority: "low", DaysWithoutOK: 5}) {
		t.Fatalf("an audit table: %+v, %v", facts.Audit, err)
	}
	if facts, err = LoadFacts(project(t, projectTOML+daemonTOML)); err != nil || facts.Audit != nil {
		t.Fatalf("no table: %+v, %v", facts.Audit, err)
	}
	for name, c := range map[string]struct{ table, want string }{
		"no settings": {"priority = \"low\"\n", "[[daemon.caretaker]] settings is missing"},
		"no priority": {"settings = \"a.toml\"\n", "[[daemon.caretaker]] priority is missing"},
		"a bad level": {"settings = \"a.toml\"\npriority = \"loud\"\n", `priority "loud"`},
		"few days":    {"settings = \"a.toml\"\npriority = \"low\"\ndays_without_ok = -1\n", "days_without_ok is -1"},
		"unknown key": {"settings = \"a.toml\"\npriority = \"low\"\nowner = \"x\"\n", "unknown key daemon.caretaker.owner"},
		"a program":   {"settings = \"a.toml\"\npriority = \"low\"\nprogram = \"x\"\n", "unknown key daemon.caretaker.program"},
		"a map_check": {"settings = \"a.toml\"\npriority = \"low\"\nmap_check = \"x\"\n", "unknown key daemon.caretaker.map_check"},
	} {
		if _, err := LoadDaemon(project(t, projectTOML+daemonTOML+"\n[[daemon.caretaker]]\nname = \"map\"\n"+c.table)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want it to say %q", name, err, c.want)
		}
	}
}

// The list is the map caretaker's alone until projects define their own: any other name, a second entry or no name is
// refused, each by what it is.
func TestOnlyOneCaretakerNamedMapLoads(t *testing.T) {
	entry := func(name string) string {
		return "\n[[daemon.caretaker]]\n" + name + "settings = \"a.toml\"\npriority = \"low\"\n"
	}
	for name, c := range map[string]struct{ toml, want string }{
		"other name": {entry("name = \"docs\"\n"), `name "docs"`},
		"no name":    {entry(""), "has no name"},
		"two":        {entry("name = \"map\"\n") + entry("name = \"map\"\n"), "2 [[daemon.caretaker]] entries"},
	} {
		if _, err := LoadDaemon(project(t, projectTOML+daemonTOML+c.toml)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want it to say %q", name, err, c.want)
		}
	}
	facts, err := LoadFacts(project(t, projectTOML+daemonTOML+entry("name = \"map\"\n")))
	if err != nil || facts.Audit == nil || facts.Audit.Settings != "a.toml" {
		t.Fatalf("the map entry: %+v, %v", facts.Audit, err)
	}
	if _, err := LoadDaemon(project(t, projectTOML+daemonTOML+"\n[daemon.audit]\nsettings = \"a.toml\"\npriority = \"low\"\n")); err == nil || !strings.Contains(err.Error(), "daemon.audit") {
		t.Errorf("the old table: %v, want it refused by name", err)
	}
}

// The landing without approval needs an author and an audit settings file with protected cards: with neither it is refused at load.
func TestTheAuditLandsWithNoApprovalOnlyWithAnAuthorAndAProtectedList(t *testing.T) {
	table := "\n[[daemon.caretaker]]\nname = \"map\"\nsettings = \"audit.toml\"\npriority = \"low\"\nland = true\n"
	audit := func(protected string) string {
		return "protected = " + protected + "\nbranch_prefix = \"wip/map-caretaker-\"\ncard_dir = \"docs/map\"\nprinciples_card = \"principles.md\"\n" +
			"map_prompt = \"a\"\ninvariant_prompt = \"b\"\nword_limit_command = \"c\"\n[[checks]]\nname = \"map\"\ncommand = \"d\"\n"
	}
	for name, c := range map[string]struct{ toml, protected, want string }{
		"no author":    {table, `["q.md"]`, "land needs an author"},
		"no protected": {table + "author = \"audit[bot]\"\n", `[]`, "has no protected cards"},
		"no file":      {table + "author = \"audit[bot]\"\n", "", "land needs the map caretaker settings"},
		"turned on":    {table + "author = \"audit[bot]\"\n", `["q.md"]`, ""},
	} {
		folder := project(t, projectTOML+daemonTOML+c.toml)
		if c.protected != "" {
			if err := os.WriteFile(filepath.Join(folder, "audit.toml"), []byte(audit(c.protected)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		facts, err := LoadFacts(folder)
		switch {
		case c.want == "" && (err != nil || !facts.Audit.Land || facts.Audit.Author != "audit[bot]"):
			t.Errorf("%s: %+v, %v", name, facts.Audit, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error %v, want it to say %q", name, err, c.want)
		}
	}
}

func TestTheChecksOfTheDaemonTableAreReadAndABadOneIsRefusedByName(t *testing.T) {
	check := func(extra string) string {
		return projectTOML + daemonTOML + "\n[[daemon.check]]\nname = \"watch\"\ncommand = [\"prog\", \"--json\"]\nlabels = [\"Bug\"]\npriority = \"high\"\n" + extra
	}
	facts, err := LoadFacts(project(t, check("")))
	if err != nil || len(facts.Checks) != 1 || facts.Checks[0].Name != "watch" || !reflect.DeepEqual(facts.Checks[0].Command, []string{"prog", "--json"}) ||
		!reflect.DeepEqual(facts.Checks[0].Labels, []string{"Bug"}) || facts.Checks[0].Priority != "high" {
		t.Fatalf("a sound check: %+v %v", facts.Checks, err)
	}
	for name, c := range map[string]struct{ text, want string }{
		"no command":     {strings.Replace(check(""), `command = ["prog", "--json"]`, "", 1), "command is missing"},
		"no priority":    {strings.Replace(check(""), `priority = "high"`, "", 1), `priority ""`},
		"bad priority":   {strings.Replace(check(""), `"high"`, `"soon"`, 1), `priority "soon"`},
		"bad name":       {strings.Replace(check(""), `"watch"`, `"../x"`, 1), `name "../x"`},
		"twice":          {check("[[daemon.check]]\nname = \"watch\"\ncommand = [\"p\"]\npriority = \"low\"\n"), "watch is listed twice"},
		"an unknown key": {check("[[daemon.check]]\nname = \"b\"\ncommand = [\"p\"]\npriority = \"low\"\nhour = 3\n"), "unknown key daemon.check.hour"},
	} {
		if _, err := LoadFacts(project(t, c.text)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want it to say %q", name, err, c.want)
		}
	}
}
