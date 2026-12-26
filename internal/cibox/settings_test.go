package cibox_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

// A settings file with an unknown key, a missing key, or a value that cannot be is refused by the key's name, before
// anything is made.
func TestASettingsFileWithAnUnknownOrMissingKeyIsRefusedByName(t *testing.T) {
	cases := map[string]struct{ from, to, want string }{
		"unknown key":        {"swap_gb = 2\n", "swap_gb = 2\nswap_mb = 2\n", "unknown key droplet.swap_mb"},
		"unknown table":      {"[programs]", "[extras]\nx = 1\n\n[programs]", "unknown key extras"},
		"missing key":        {"image = \"ubuntu-24-04-x64\"\n", "", "droplet.image is missing"},
		"missing in a sweep": {"setting = \"SWEEP_CHECK_DAYS\"\n", "", "sweep.setting is empty"},
		"empty list":         {`once = ["SPEND_CAP"]`, `once = []`, "settings.once is empty"},
		"relative path":      {`home = "/srv/box"`, `home = "srv/box"`, "folders.home"},
		"windows path":       {`bin = "/srv/box/bin"`, `bin = 'C:\box\bin'`, "folders.bin"},
		"not a host name":    {`name = "example-ci"`, `name = "Example CI"`, "droplet.name"},
		"one pod secret":     {`pod_oauth = ["POD_OAUTH_ID", "POD_OAUTH_SECRET"]`, `pod_oauth = ["POD_OAUTH_ID"]`, "secrets.pod_oauth names two settings"},
		"trial may be live":  {`name_prefix = "example-trial-"`, `name_prefix = "example-"`, "trial.name_prefix"},
		"sweep job unknown":  {`job = "downloads-check"`, `job = "nope"`, `sweep.job "nope"`},
		"daemon key missing": {"log_prefix = \".\"\n", "", "daemon.log_prefix is missing"},
		"optional is fine":   {"caretaker", "caretaker", ""},
	}
	for name, c := range cases {
		text := strings.Replace(boxtest.Text, c.from, c.to, 1)
		if c.from == "caretaker" {
			text = boxtest.Text
		}
		if c.from != "caretaker" && text == boxtest.Text {
			t.Fatalf("%s: the case changes nothing", name)
		}
		_, err := cibox.Parse(text, "box.toml")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error %v, want one naming %q", name, err, c.want)
		}
	}
}

// A Linux path in the settings file reads the same on every system: a path on the box is joined with "/", never with
// the computer's own separator.
func TestALinuxPathInTheSettingsReadsTheSameOnEverySystem(t *testing.T) {
	s, err := cibox.Parse(boxtest.Text, "box.toml")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		s.SettingsFile(): "/srv/box/settings.env", s.ToolsFile(): "/srv/box/daemon/tools.json", s.CredsDir(): "/srv/box/.config/example-ci",
		s.JobConfig(): "/srv/box/.config/example-ci/job-runner.toml", s.Program("cistore"): "/usr/local/bin/cistore",
		s.DaemonFile(): "/etc/landing/daemons/example.toml", s.Pages.Socket(): "/run/example-pages/caddy.sock",
	}
	for got, expected := range want {
		if got != expected {
			t.Errorf("got %q, want %q", got, expected)
		}
	}
}

const landingTable = `
[landing]
start_script = "ci/start.sh"
scope_command = ["/usr/bin/scope", "--json"]
scope_user = "agent"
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

// The settings file is the one the project's factory.toml's [ci_box] table names, inside the project, and what [landing] holds is
// read from the same factory.toml, not said twice.
func TestTheSettingsFileIsNamedByTheFactoryTomlAndTakesLandingFromIt(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tools", "box.toml"), []byte(boxtest.Text), 0o644); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{"[ci_box]\nsettings = \"tools/box.toml\"\n": "[landing]", "[ci_box]\nsettings = \"../box.toml\"\n": "inside it", "[landing]\nscope_user = \"agent\"\n": "[ci_box]"} {
		if err := os.WriteFile(filepath.Join(root, "factory.toml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := cibox.Load("", root); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: the error is %v, want one with %q", text, err, want)
		}
	}
	for name, text := range map[string]string{"tools/box.toml": boxtest.Text, "factory.toml": "[ci_box]\nsettings = \"tools/box.toml\"\n" + landingTable} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	box, err := cibox.Load("", filepath.Join(root, "tools"))
	if err != nil {
		t.Fatal(err)
	}
	if box.Landing.ScopeUser != "agent" || box.Droplet.Name != "example-ci" || box.Root != root {
		t.Errorf("read %q, %q in %q", box.Landing.ScopeUser, box.Droplet.Name, box.Root)
	}
}

// A trial name is the trial prefix and up to the limit of lower-case letters or digits, so no trial name is ever the live box's.
func TestATrialNameCanNeverBeTheLiveBoxs(t *testing.T) {
	trial := boxtest.Box(t).Trial
	for name, ok := range map[string]bool{"example-trial-a1": true, "example-trial-abcdefghijkl": true, "example-trial-abcdefghijklm": false, "example-trial-": false,
		"example-trial-A": false, "example-ci": false, "example-trial-a-b": false, "xexample-trial-a": false} {
		if got := trial.Refusal(name) == ""; got != ok {
			t.Errorf("%q: trial %v, want %v", name, got, ok)
		}
	}
	if want := "'example-ci' is not a trial name: use example-trial- and up to 12 letters or digits"; trial.Refusal("example-ci") != want {
		t.Errorf("refusal %q", trial.Refusal("example-ci"))
	}
}

// The project's [dev_pod] part is optional and refused by its key when it cannot work: a path outside the local folder, a paid key with no file to name it, a
// file name the Factory gives itself, or a Claude token with no model.
func TestTheDevPodPartIsOptionalAndRefusedByItsKey(t *testing.T) {
	cases := map[string]struct{ table, want string }{
		"none":               {"", ""},
		"whole":              {"[dev_pod]\nmodel = \"m\"\npaid_key = \"K\"\npaid_key_file = \"s\"\nclaude_token_file = \"a/b.json\"\n[dev_pod.files]\ns = \"a/s.env\"\n", ""},
		"outside the folder": {"[dev_pod]\nextra_file = \"../x.toml\"\n", "dev_pod.extra_file"},
		"paid key alone":     {"[dev_pod]\npaid_key = \"K\"\n", "go together"},
		"unknown file":       {"[dev_pod]\npaid_key = \"K\"\npaid_key_file = \"s\"\n", "not a name in dev_pod.files"},
		"the app key's name": {"[dev_pod.files]\napp_key = \"x\"\n", "dev_pod.files.app_key"},
		"token, no model":    {"[dev_pod]\nclaude_token_file = \"a.json\"\n", "dev_pod.model is needed"},
		"unknown key":        {"[dev_pod]\nnote = \"x\"\n", "unknown key dev_pod.note"},
	}
	for name, c := range cases {
		_, err := cibox.Parse(boxtest.Text+"\n"+c.table, "box.toml")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error %v, want one naming %q", name, err, c.want)
		}
	}
}

// The session bot is named once, in the factory.toml: the settings file may leave its login and email out, and a value it gives wins.
func TestTheDevBotComesFromTheFactoryTomlUnlessTheSettingsNameIt(t *testing.T) {
	const factory = "dev_bot = \"project-dev[bot]\"\ndev_bot_id = 42\n\n[ci_box]\nsettings = \"tools/box.toml\"\n"
	noBot := strings.NewReplacer("dev_bot = \"example-dev[bot]\"\n", "", "dev_email = \"2+example-dev[bot]@users.noreply.example.test\"\n", "").Replace(boxtest.Text)
	if noBot == boxtest.Text {
		t.Fatal("the fixture's bot lines are not there to remove")
	}
	ownLogin := strings.Replace(noBot, "[daemon]\n", "[daemon]\ndev_bot = \"own-dev[bot]\"\n", 1)
	for name, c := range map[string]struct{ settings, factory, bot, email, refused string }{
		"left out":       {noBot, factory, "project-dev[bot]", "42+project-dev[bot]@users.noreply.github.com", ""},
		"settings win":   {boxtest.Text, factory, "example-dev[bot]", "2+example-dev[bot]@users.noreply.example.test", ""},
		"email only own": {strings.Replace(noBot, "[daemon]\n", "[daemon]\ndev_email = \"own@example.test\"\n", 1), factory, "project-dev[bot]", "own@example.test", ""},
		// The factory.toml's values are read only when needed: one of the wrong type does not stop a file that names both.
		"both own, factory id not a number": {boxtest.Text, "dev_bot_id = \"x\"\n\n[ci_box]\nsettings = \"tools/box.toml\"\n", "example-dev[bot]", "2+example-dev[bot]@users.noreply.example.test", ""},
		"neither names":                     {noBot, "[ci_box]\nsettings = \"tools/box.toml\"\n", "", "", "daemon.dev_bot is missing"},
		"login, no id":                      {noBot, "dev_bot = \"project-dev[bot]\"\n\n[ci_box]\nsettings = \"tools/box.toml\"\n", "", "", "daemon.dev_email is missing"},
		// An own login is never paired with the factory.toml's id: that would be another account's email.
		"own login, no email": {ownLogin, factory, "", "", "daemon.dev_email is missing"},
		"blank login":         {strings.Replace(noBot, "[daemon]\n", "[daemon]\ndev_bot = \" \"\n", 1), factory, "", "", "daemon.dev_bot is blank"},
	} {
		root := boxtest.ProjectWith(t, c.settings)
		if err := os.WriteFile(filepath.Join(root, "factory.toml"), []byte(c.factory+boxtest.LandingTable), 0o644); err != nil {
			t.Fatal(err)
		}
		box, err := cibox.Load("", root)
		if c.refused != "" {
			if err == nil || !strings.Contains(err.Error(), c.refused) {
				t.Errorf("%s: got %v, want a refusal %q", name, err, c.refused)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if box.Daemon.DevBot != c.bot || box.Daemon.DevEmail != c.email {
			t.Errorf("%s: the bot is %q, %q; want %q, %q", name, box.Daemon.DevBot, box.Daemon.DevEmail, c.bot, c.email)
		}
	}
}

// A settings file may leave out the PC's folder name, the sudoers file and the deploy-key file, which are then the Factory's own names, and the box's credentials
// folder, which is then `<config>/<[pc] folder>`; one that names them keeps them, and a file missing any other required key is still refused.
func TestASettingsFileMayLeaveOutTheNamesTheFactoryDefaultsAndNoOthers(t *testing.T) {
	without := strings.NewReplacer("folder = \"example-ci\"\n", "", "sudoers = \"/etc/sudoers.d/example-ci\"\n", "", "deploy_key_file = \".ssh/example_deploy\"\n", "")
	text := without.Replace(boxtest.Text)
	if text == boxtest.Text {
		t.Fatal("nothing was left out")
	}
	s, err := cibox.Parse(text, "box.toml")
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]string{
		"pc.folder": s.PC.Folder, "users.sudoers": s.Users.Sudoers, "pc.deploy_key_file": s.PC.DeployKeyFile, "the box's credentials": s.CredsDir(),
	} {
		want := map[string]string{"pc.folder": cibox.DefaultPCFolder, "users.sudoers": cibox.DefaultSudoers, "pc.deploy_key_file": cibox.DefaultDeployKeyFile,
			"the box's credentials": "/srv/box/.config/" + cibox.DefaultPCFolder}[name]
		if got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	for _, line := range []string{"folder = \"example-ci\"\n", "sudoers = \"/etc/sudoers.d/example-ci\"\n", "deploy_key_file = \".ssh/example_deploy\"\n"} {
		key, _, _ := strings.Cut(line, " ")
		if _, err := cibox.Parse(strings.Replace(boxtest.Text, line, key+" = \"\"\n", 1), "box.toml"); err == nil {
			t.Errorf("%s written empty was accepted", key)
		}
	}
	named, err := cibox.Parse(boxtest.Text, "box.toml")
	if err != nil || named.CredsDir() != "/srv/box/.config/example-ci" || named.Users.Sudoers != "/etc/sudoers.d/example-ci" || named.PC.DeployKeyFile != ".ssh/example_deploy" {
		t.Errorf("a file naming today's values gave %+v (%v)", named.PC, err)
	}
	own, err := cibox.Parse(strings.Replace(boxtest.Text, "config = \"/srv/box/.config\"\n", "config = \"/srv/box/.config\"\ncredentials = \"/srv/box/creds\"\n", 1), "box.toml")
	if err != nil || own.CredsDir() != "/srv/box/creds" {
		t.Errorf("a credentials folder of its own gave %q (%v)", own.CredsDir(), err)
	}
	for key, from := range map[string]string{"users.broker is missing": "broker = \"nats\"\n", "pc.settings_file is missing": "settings_file = \"example/settings.env\"\n", "pc.cistore_config is missing": "cistore_config = \"tools/cistore.toml\"\n"} {
		if _, err := cibox.Parse(strings.Replace(text, from, "", 1), "box.toml"); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("a file without %q gave %v", key, err)
		}
	}
}

// repository_setting is an optional key of [pages]: a settings file without it loads, one with it keeps its name, and a misspelling is still refused.
func TestThePagesRepositorySettingIsOptional(t *testing.T) {
	without, err := cibox.Parse(boxtest.Text, "box.toml")
	if err != nil || without.Pages.RepositorySetting != "" {
		t.Fatalf("without the key: %v, %q", err, without.Pages.RepositorySetting)
	}
	with, err := cibox.Parse(strings.Replace(boxtest.Text, "reader_setting =", "repository_setting = \"PAGES_REPOSITORY\"\nreader_setting =", 1), "box.toml")
	if err != nil || with.Pages.RepositorySetting != "PAGES_REPOSITORY" {
		t.Fatalf("with the key: %v, %q", err, with.Pages.RepositorySetting)
	}
	if _, err := cibox.Parse(strings.Replace(boxtest.Text, "reader_setting =", "repository_settings = \"X\"\nreader_setting =", 1), "box.toml"); err == nil {
		t.Error("a misspelt key was accepted")
	}
}
