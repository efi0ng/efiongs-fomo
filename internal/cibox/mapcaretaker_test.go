package cibox_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

const auditSession = `model = "gpt-test"
harness = "opencode"
model_key_env = "MODEL_KEY"
wait_minutes = 5
renew_minutes = 5
inactive_minutes = 15
model_cap_usd = 1.00
pod_cap_usd = 0.50
work_dir = "/work/review"
base_branch = "master"
work_user = "agent"
record_dir = "records"

[model_login]
subject = "models.login"

[git]
repo_url = "https://example.test/acme/project.git"
author_name = "a"
author_email = "a@example.test"

[commands]
setup = "true"
install = "true"
check = "true"
run = "true"
after = "true @CARD@"
second_prompt = "true @CARD@"

[limits]
setup_seconds = 300
install_seconds = 300
harness_seconds = 840
after_seconds = 180
second_seconds = 600
`

// withAuditText is the box file with the audit's job, schedule and table, whose job has the time limit.
func withAuditText(limit string) string {
	text := strings.Replace(boxtest.Text, `app_key_file = "APP_KEY_FILE"`, "app_key_file = \"APP_KEY_FILE\"\ncaretaker_key_file = \"AUDIT_KEY_FILE\"", 1)
	text = strings.Replace(text, `box = ["POOL_KEY", "LOG_KEY"]`, `box = ["POOL_KEY", "LOG_KEY", "AUDIT_CLIENT_ID"]`, 1)
	text = strings.Replace(text, `box = ["OWNER",`, `box = ["AUDIT_POD_CAP", "OWNER",`, 1)
	return text + "\n[[job]]\nname = \"map-caretaker\"\nkind = \"map-caretaker\"\ntime_limit_seconds = " + limit + "\n\n[[sweep]]\nname = \"map-caretaker\"\nsetting = \"SWEEP_CHECK_DAYS\"\njob = \"map-caretaker\"\ntask = \"map-caretaker\"\n" +
		"\n[map_caretaker]\nsettings = \"tools/audit.toml\"\nsession = \"tools/session.toml\"\nclient_id_secret = \"AUDIT_CLIENT_ID\"\npod_cap_setting = \"AUDIT_POD_CAP\"\n"
}

func loadAudit(t *testing.T, text string) error {
	t.Helper()
	root := boxtest.ProjectWith(t, text)
	if err := os.WriteFile(filepath.Join(root, "tools", "session.toml"), []byte(auditSession), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := cibox.Load("", root)
	return err
}

// The audit's job time limit must cover the longest a run can take by the session settings: the wait for a pod (5 minutes), each stage, the second pass and
// the after command (the second pass's prompt command is held to it too), and the job's own fetch and release. One second less is refused by the numbers.
// The table must name the job, and the names it gives must be ones the box is given.
func TestTheAuditJobsTimeLimitCoversTheWaitBothPassesAndAfterAndItsTableIsHeldToTheBoxsLists(t *testing.T) {
	const bound = 5*60 + 300 + 300 + 840 + 180 + 600 + 180 + 120
	if err := loadAudit(t, withAuditText("2820")); err != nil {
		t.Fatalf("a limit of %d: %v", bound, err)
	}
	if err := loadAudit(t, withAuditText("2819")); err == nil || !strings.Contains(err.Error(), "2819 is less than the 2820") {
		t.Errorf("a limit one second short: %v", err)
	}
	cases := map[string]struct{ from, to, want string }{
		"no table":           {"\n[map_caretaker]\nsettings = \"tools/audit.toml\"\nsession = \"tools/session.toml\"\nclient_id_secret = \"AUDIT_CLIENT_ID\"\npod_cap_setting = \"AUDIT_POD_CAP\"\n", "", "needs the [map_caretaker] table"},
		"secret not sent":    {`client_id_secret = "AUDIT_CLIENT_ID"`, `client_id_secret = "OTHER"`, "is not in secrets.box"},
		"setting not held":   {`pod_cap_setting = "AUDIT_POD_CAP"`, `pod_cap_setting = "OTHER"`, "is not in settings.box"},
		"no App key":         {`caretaker_key_file = "AUDIT_KEY_FILE"`, "", "secrets.caretaker_key_file"},
		"outside the folder": {`session = "tools/session.toml"`, `session = "../session.toml"`, "inside the project"},
	}
	for name, c := range cases {
		text := strings.Replace(withAuditText("2820"), c.from, c.to, 1)
		if _, err := cibox.Parse(text, "box.toml"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want one naming %q", name, err, c.want)
		}
	}
}
