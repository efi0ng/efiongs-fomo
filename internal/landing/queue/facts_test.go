package queue

import (
	"os"
	"path/filepath"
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
`

const daemonTOML = `
[daemon]
owner = "the-owner"
accept_label = "accept-flaky"
result_marker = "acme-landing"
soak_marker = "acme-soak"
review_marker = "acme-review"
head_result_marker = "acme-head-result"
session_bot = "acme-dev[bot]"
`

func project(t *testing.T, text string) string {
	t.Helper()
	folder := t.TempDir()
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
		Markers: Markers{Result: "acme-landing", Soak: "acme-soak", Review: "acme-review", HeadResult: "acme-head-result", LandingBot: "acme-landing[bot]", SessionBot: "acme-dev[bot]"}}
	if facts != want {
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
		{"a missing key", projectTOML + strings.Replace(daemonTOML, "soak_marker = \"acme-soak\"\n", "", 1), "[daemon] soak_marker is missing"},
		{"an empty key", projectTOML + strings.Replace(daemonTOML, "owner = \"the-owner\"", "owner = \" \"", 1), "[daemon] owner is empty"},
	}
	for _, tc := range cases {
		if _, err := LoadDaemon(project(t, tc.text)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want it to say %q", tc.name, err, tc.want)
		}
	}
}
