package poolfile_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
)

const template = `# the project's comment
prefix = "live-"  # keep this
max_pods = 9
lease_minutes = 15
idle_minutes = 5
backstop_minutes = 15

[dev]
name_prefix = "live-dev-"

[landing]
reserve = 1
name_prefix = "live-landing-"
`

// A trial's pool file has its own prefixes and short limits, and every other line, comment and limit stays as the project wrote it.
func TestATrialsPoolFileHasItsOwnPrefixesAndShortLimitsAndNothingElseChanges(t *testing.T) {
	trial := cibox.Trial{NamePrefix: "t-", MaxSuffix: 12, PodPrefix: "tp-", DevPrefix: "td-", LandingPrefix: "tl-", LeaseMinutes: 15, IdleMinutes: 2, BackstopMinutes: 3}
	got, err := poolfile.Trial(template, trial, "t-ab1")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(`"live-"  # keep this`, `"tp-ab1-"  # keep this`, `"live-dev-"`, `"td-ab1-"`, `"live-landing-"`, `"tl-ab1-"`, "idle_minutes = 5", "idle_minutes = 2", "backstop_minutes = 15", "backstop_minutes = 3").Replace(template)
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if _, err := poolfile.Trial(strings.Replace(template, "[dev]\nname_prefix", "[dev]\nother", 1), trial, "t-ab1"); err == nil || !strings.Contains(err.Error(), "0 name_prefix lines in [dev]") {
		t.Errorf("a pool file with no dev prefix: %v", err)
	}
	if _, err := poolfile.Fill("a @TAILNET_IP@ @OTHER@", []string{"TAILNET_IP"}, map[string]string{"TAILNET_IP": "1"}); err == nil || !strings.Contains(err.Error(), "@OTHER@") {
		t.Errorf("a mark left without a value: %v", err)
	}
}
