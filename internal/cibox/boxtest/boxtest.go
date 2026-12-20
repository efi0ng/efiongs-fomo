// Package boxtest is a project's box settings built for tests: neutral example names, every key the type has.
package boxtest

import (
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

[users]
daemon = "ci"
broker = "nats"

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

[programs]
dir = "/usr/local/bin"

[pool]
dir = "/etc/pod-pool"
broker_port = 4222
template = "tools/box/pod-pool.toml"

[daemon]
name = "example"

[pc]
folder = "example-ci"
settings_file = "example/settings.env"
cistore_config = "tools/cistore.toml"

[secrets]
box = ["POOL_KEY", "LOG_KEY"]
required = ["POOL_KEY"]
trial = ["POOL_KEY"]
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

[[sweep]]
name = "full-suite"
setting = "SWEEP_SUITE_DAYS"
note = "when main moves"

[[sweep]]
name = "downloads"
setting = "SWEEP_CHECK_DAYS"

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
