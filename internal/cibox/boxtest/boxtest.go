// Package boxtest is a project's box settings built for tests: neutral example names, every key the type has.
package boxtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// Text is a whole, valid settings file.
const Text = `[droplet]
name = "example-ci"
size = "s-1vcpu-1gb"
image = "ubuntu-24-04-x64"
swap_gb = 2
repo = "git@example.test:acme/project.git"
label = "example"
host_key = "git.example.test ssh-ed25519 AAAAexamplekey"

[users]
daemon = "ci"
broker = "nats"
broker_home = "/var/lib/nats"
scope_home = "/var/lib/scope"
sudoers = "/etc/sudoers.d/example-ci"

[folders]
home = "/srv/box"
app = "/srv/box/project"
work = "/srv/box/work"
jobs_work = "/srv/box/jobs-work"
job_logs = "/srv/box/job-logs"
daemon = "/srv/box/daemon"
review = "/srv/box/review"
bin = "/srv/box/bin"
config = "/srv/box/.config"

[services]
daemon = "example-daemon"
broker = "example-nats"
pool = "example-pool"
cistore = "example-cistore"
jobs = "example-jobs"
needs_you = "example-needs-you"
memory = "example-memory"
provision = "example-provision"
provision_script = "tools/box/provision.sh"

[programs]
dir = "/usr/local/bin"

[pool]
dir = "/etc/pod-pool"
broker_port = 4222
template = "tools/box/pod-pool.toml"
pod_tag = "tag:example-pod"

[daemon]
name = "example"
repo = "acme/project"
log_prefix = "."
client_id_secret = "APP_CLIENT_ID"
tools = ["cistore", "job-runner", "review"]
progress = ["/srv/box/venv/bin/python", "-m", "tools.progress", "link"]
dev_bot = "example-dev[bot]"
dev_email = "2+example-dev[bot]@users.noreply.example.test"
review_repos = "tools/review_repos.toml"

[pc]
folder = "example-ci"
settings_file = "example/settings.env"
cistore_config = "tools/cistore.toml"
deploy_key_file = ".ssh/example_deploy"

[secrets]
box = ["POOL_KEY", "LOG_KEY"]
required = ["POOL_KEY"]
trial = ["POOL_KEY"]
trial_required = ["POOL_KEY"]
bucket = ["BUCKET_NAME"]
pod_oauth = ["POD_OAUTH_ID", "POD_OAUTH_SECRET"]
app_key_file = "APP_KEY_FILE"

[settings]
box = ["OWNER", "READY_LIMIT", "SWEEP_SUITE_DAYS", "SWEEP_CHECK_DAYS", "PAGES_READER"]
settable = ["READY_LIMIT", "SWEEP_SUITE_DAYS", "SWEEP_CHECK_DAYS", "PAGES_READER"]
once = ["SPEND_CAP"]

[trial]
name_prefix = "example-trial-"
max_suffix = 12
pod_prefix = "example-trialpods-"
dev_prefix = "example-trialdev-"
landing_prefix = "example-trialci-"
lease_minutes = 15
idle_minutes = 2
backstop_minutes = 3

[[job]]
name = "pr-test"
kind = "test"
time_limit_seconds = 3600

[[job]]
name = "full-suite"
kind = "suite"
time_limit_seconds = 7200

[[job]]
name = "review"
kind = "review"
time_limit_seconds = 3600

[[job]]
name = "downloads-check"
kind = "downloads-check"
time_limit_seconds = 600

[[sweep]]
name = "full-suite"
setting = "SWEEP_SUITE_DAYS"
job = "full-suite"
task = "suite"
note = "when main moves"

[[sweep]]
name = "downloads"
setting = "SWEEP_CHECK_DAYS"
job = "downloads-check"
task = "check:downloads"

[pages]
user = "pages"
home = "/var/lib/pages"
root = "/srv/pages"
config_dir = "/etc/example-pages"
socket_dir = "/run/example-pages"
service = "example-pages"
pull_service = "example-pages-pull"
reader_setting = "PAGES_READER"
key_file_secret = "PAGES_KEY_FILE"
tools_dir = "/usr/local/lib/example-tools"
`

// Box is the settings of Text with no project folder.
func Box(t *testing.T) *cibox.Box {
	t.Helper()
	s, err := cibox.Parse(Text, "box.toml")
	if err != nil {
		t.Fatal(err)
	}
	return &cibox.Box{Settings: s, Root: t.TempDir()}
}

// LandingTable is the [landing] table a project's factory.toml holds.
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

// Project is a project folder: its factory.toml (with [ci_box] and [landing]) and the settings file it names.
func Project(t *testing.T) string { return ProjectWith(t, Text) }

// ProjectWith is Project with the settings text given: a test's own change of Text.
func ProjectWith(t *testing.T, text string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"tools/box.toml": text, "factory.toml": "[ci_box]\nsettings = \"tools/box.toml\"\n" + LandingTable} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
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
