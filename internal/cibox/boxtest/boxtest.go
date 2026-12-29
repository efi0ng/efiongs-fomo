// Package boxtest is the box files and product files built for tests: neutral example names.
package boxtest

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// LandingTable is the [landing] table a product's factory.toml holds.
const LandingTable = `
[landing]
start_script = "ci/start.sh"
scope_command = ["/usr/bin/scope", "--json"]
scope_user = "scope"
floor_paths = ["ci/**"]
floor_tests = ["t/test_scope.py"]
card_paths = ["docs/map/?*.md"]
deploy_key = "/srv/box/.ssh/deploy"
deploy_key_proof = "/etc/box-deploy.sha256"
bot_login = "example-bot[bot]"
bot_name = "example-bot[bot]"
bot_email = "1+example-bot[bot]@users.noreply.example.test"
spend_key = "SPEND_CAP"
spend_default = 0.67
spend_ceiling = 2.00
suite_spend = 0.67
cards = ["Example Card"]

[landing.limits]
scope_seconds = 120
git_seconds = 120
clone_seconds = 600
command_seconds = 300
ready_seconds = 300
renting_seconds = 900
pod_cap_seconds = 1652
renew_seconds = 300
poll_seconds = 5
grace_seconds = 20
max_failed_starts = 5
removed_before_use = 2
min_free_cpus = 8
max_slowdown = 2
`

// CentralText is a whole, valid box file of a central Droplet, with only its required keys.
const CentralText = `[droplet]
name = "example-factory"
tag = "tag:example-factory"
pod_tag = "tag:example-pod"

[app]
bot_login = "example-bot[bot]"
bot_id = 1
client_id_secret = "APP_CLIENT_ID"
key_file_secret = "APP_KEY_FILE"

[pods]
image = "registry.example/test:1"
dev_image = "registry.example/dev:1"
min_cuda = "12.8"
max_pods = 6
max_price_per_hour = 1.10

[[pods.provider]]
name = "runpod"
key_secret = "RUNPOD_API_KEY_FOR_POOL"
cards = ["Example Card"]

[[product]]
repo = "acme/project"
box = "example-product"
tag = "tag:example-product"
settings = "tools/box/product.toml"

[[review.repo]]
name = "acme/factory"
config = "review.toml"
template = "docs/prompt.md"

[secrets]
box = ["APP_CLIENT_ID", "RUNPOD_API_KEY_FOR_POOL"]
required = ["RUNPOD_API_KEY_FOR_POOL"]
trial = ["RUNPOD_API_KEY_FOR_POOL"]
trial_required = ["RUNPOD_API_KEY_FOR_POOL"]
pod_oauth = ["POD_OAUTH_ID", "POD_OAUTH_SECRET"]

[settings]
box = ["PAGES_READER"]
settable = ["PAGES_READER"]
`

// Central is the box of CentralText, its root an empty folder.
func Central(t *testing.T) *cibox.Box {
	t.Helper()
	b, err := cibox.CentralBox(CentralText, "central.toml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// CentralCaretakerText is CentralText whose product has a map caretaker, with the secrets and setting it names.
func CentralCaretakerText() string {
	text := strings.Replace(CentralText, "settings = \"tools/box/product.toml\"\n", `settings = "tools/box/product.toml"

[product.caretaker]
session = "tools/audit/session.toml"
client_id_secret = "CARETAKER_CLIENT_ID"
key_file_secret = "CARETAKER_KEY_FILE"
pod_cap_setting = "CARETAKER_POD_CAP"
`, 1)
	text = strings.Replace(text, `box = ["APP_CLIENT_ID", `, `box = ["APP_CLIENT_ID", "CARETAKER_CLIENT_ID", `, 1)
	return strings.Replace(text, `box = ["PAGES_READER"]`, `box = ["PAGES_READER", "CARETAKER_POD_CAP"]`, 1)
}

// CentralEntriesText is CentralCaretakerText with two [[caretaker]] entries, of periods 1 and 7, that both name the
// product's caretaker App's secrets.
func CentralEntriesText() string {
	entry := func(repo, place, days string) string {
		return "[[caretaker]]\nrepo = \"" + repo + "\"\nlog_prefix = \"" + place + "\"\ndays = " + days + `
session = "caretaker.toml"
client_id_secret = "CARETAKER_CLIENT_ID"
key_file_secret = "CARETAKER_KEY_FILE"

`
	}
	return strings.Replace(CentralCaretakerText(), "[secrets]", entry("acme/tools", "caretakers/tools", "1")+entry("acme/skills", "caretakers/skills", "7")+"[secrets]", 1)
}

// ProductSettings is a product box's settings file.
const ProductSettings = `[droplet]
size = "s-2vcpu-4gb"

[services]
provision_script = "tools/box/provision.sh"
`

// ProductFactoryToml is a product's factory.toml as its box reads it: the branch it lands on, its [landing] table and
// one scheduled check.
const ProductFactoryToml = `[plan]
base = "main"
` + LandingTable + `
[[daemon.check]]
name = "downloads"
command = ["tools/downloads"]
priority = "low"
`
