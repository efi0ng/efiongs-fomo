package devpodsettings_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/devpodsettings"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

const devPodTable = `
[dev_pod]
extra_file = "example/account.toml"
paid_key = "PAID_KEY"
paid_key_file = "secrets"
model = "example-model"
claude_token_file = "example/claude.json"

[dev_pod.files]
secrets = "example/secrets.env"
settings = "example/settings.env"
`

// botTable names the dev bot's own secrets file (the files entry eva_secrets) as the one whose APP_KEY_PATH setting is the App key file dev pods get.
const botTable = `
[dev_pod]
app_key_from = "eva_secrets"
app_key_setting = "APP_KEY_PATH"

[dev_pod.files]
eva_secrets = "example/bot.env"
denylist = "example/denylist.txt"
`

// project is a dev pod project file that leaves the machine's facts to the machine file.
const project = `work_user = "agent"
wait_minutes = 10
idle_minutes = 30
repos = ["/home/agent/work/main"]
setup_seconds = 600
update_seconds = 300
[commands]
setup = "true"
[report]
kind = "dev-pod"
`

const account = `[[targets]]
name = "account"
address = "localhost"
port = 22
user = "account"
host_key = "ssh-ed25519 AAAAexample"
os = "linux"
folder = "/home/account"
`

type pc struct {
	t      *testing.T
	box    *cibox.Box
	where  cibox.Where
	folder string
	local  string
	values map[string]string
	// denylist is what the global git setting gives.
	denylist string
}

// newPC is a computer with a complete pool login (the log store's reports too) in its credentials folder, and a box file with the [dev_pod] table.
func newPC(t *testing.T, devPod string) *pc {
	t.Helper()
	b, err := cibox.CentralBox(boxtest.CentralText+devPod, "central.toml", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	p := &pc{t: t, box: b, values: map[string]string{"APP_KEY_FILE": "/keys/app.pem"}}
	p.where = cibox.Where{Root: b.Root, Home: home, GOOS: "linux", Environ: []string{"XDG_CONFIG_HOME=" + filepath.Join(home, "cfg")}}
	p.local = cibox.LocalFolder(p.where)
	p.folder = b.Credentials(p.where)
	for name, text := range map[string]string{"agent.json": "x", "monitor.json": "x", "computer_ssh_key": "x", "driver.json": "x",
		"pod-pool.toml": "[broker]\nurl = \"nats://100.64.0.7:4222\"\n", "cistore.toml": "[broker]\nurl = \"nats://100.64.0.7:4222\"\n"} {
		p.write(filepath.Join(p.folder, name), text)
	}
	return p
}

func (p *pc) write(path, text string) {
	p.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pc) computer() devpodsettings.Computer {
	return devpodsettings.Computer{Box: p.box, Where: p.where, Get: func(n string) string { return p.values[n] }, Denylist: func() string { return p.denylist }}
}

// load is what the Factory's own reader makes of the written file.
func (p *pc) load(machine string) (config.Config, error) {
	return config.Load(config.Source{Project: filepath.Join(p.writeProject(), "dev-pod.toml"), Machine: machine})
}

func (p *pc) writeProject() string {
	dir := p.t.TempDir()
	p.write(filepath.Join(dir, "dev-pod.toml"), project)
	return dir
}

// The Factory's own reader accepts the file written, with and without the project's extra text, and sees the pool login's files, the project's names for the
// files and the extra text's targets; a missing extra file adds nothing. The file holds names of files, never a value.
func TestTheDevPodReaderAcceptsTheFileWithAndWithoutTheExtraText(t *testing.T) {
	p := newPC(t, devPodTable)
	machine := filepath.Join(t.TempDir(), "dev-pod.toml")
	if _, err := p.computer().Write(machine); err != nil {
		t.Fatal(err)
	}
	got, err := p.load(machine)
	if err != nil {
		t.Fatalf("without the extra text: %v", err)
	}
	slash := filepath.ToSlash
	if got.Pool.URL != "nats://100.64.0.7:4222" || got.Pool.CredentialsFile != slash(filepath.Join(p.folder, "agent.json")) || got.PoolSSHKeyFile != slash(filepath.Join(p.folder, "computer_ssh_key")) ||
		got.Report == nil || got.Report.DriverCredentialsFile != slash(filepath.Join(p.folder, "driver.json")) || len(got.Targets) != 0 {
		t.Errorf("read %+v", got)
	}
	if got.Files["secrets"] != slash(filepath.Join(p.local, "example/secrets.env")) || got.Files["app_key"] != "/keys/app.pem" || got.PaidKeyName != "PAID_KEY" ||
		got.PaidKeyFile != got.Files["secrets"] || got.ModelLogin == nil || got.ModelLogin.Model != "example-model" {
		t.Errorf("read %+v", got)
	}
	p.write(filepath.Join(p.local, "example/account.toml"), account)
	if _, err := p.computer().Write(machine); err != nil {
		t.Fatal(err)
	}
	if got, err = p.load(machine); err != nil || len(got.Targets) != 1 || got.Targets[0].Name != "account" {
		t.Fatalf("with the extra text: %v, %+v", err, got.Targets)
	}
	text, _ := os.ReadFile(machine)
	if strings.Contains(string(text), "sentinel") || !strings.Contains(string(text), `app_key = "/keys/app.pem"`) {
		t.Errorf("the file:\n%s", text)
	}
	bare := newPC(t, "")
	bareMachine := filepath.Join(t.TempDir(), "bare.toml")
	if _, err := bare.computer().Write(bareMachine); err != nil {
		t.Fatal(err)
	}
	if _, err := bare.load(bareMachine); err != nil {
		t.Errorf("a box file with no [dev_pod]: %v", err)
	}
}

// Nothing is written, and one line says why, for a pool login that is incomplete, a pool file that does not name the broker, and extra text that holds a key of
// its own, is not TOML or gives a table twice.
func TestTheFileIsRefusedForALoginOrExtraTextThatDoesNotFit(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*pc)
		want   string
	}{
		"no login":    {func(p *pc) { os.Remove(filepath.Join(p.folder, "agent.json")) }, "no pod pool login in " + "%FOLDER%" + " (agent.json): run ci-box computer set-up first"},
		"no broker":   {func(p *pc) { p.write(filepath.Join(p.folder, "pod-pool.toml"), "x = 1\n") }, "pod-pool.toml does not name the broker ([broker] url)"},
		"a key":       {func(p *pc) { p.write(filepath.Join(p.local, "example/account.toml"), "feed_dir = \"/x\"\n") }, "gives the key feed_dir: it holds tables only"},
		"not TOML":    {func(p *pc) { p.write(filepath.Join(p.local, "example/account.toml"), "[[targets\n") }, "account.toml is not TOML"},
		"a table too": {func(p *pc) { p.write(filepath.Join(p.local, "example/account.toml"), "[pool]\nurl = \"x\"\n") }, "a table is given twice"},
	} {
		p := newPC(t, devPodTable)
		c.change(p)
		machine := filepath.Join(t.TempDir(), "dev-pod.toml")
		_, err := p.computer().Write(machine)
		want := strings.ReplaceAll(c.want, "%FOLDER%", p.folder)
		if _, statErr := os.Stat(machine); err == nil || !strings.Contains(err.Error(), want) || statErr == nil {
			t.Errorf("%s: %v (written: %v), want %q", name, err, statErr == nil, want)
		}
	}
}

// A write that fails leaves the old machine file whole: its folder cannot take a staged file, and the old one is read as it was.
func TestAFailedWriteLeavesTheOldMachineFileWhole(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a folder that refuses a new file needs a user without the right to override it")
	}
	p := newPC(t, devPodTable)
	dir := filepath.Join(t.TempDir(), "cfg")
	machine := filepath.Join(dir, "dev-pod.toml")
	p.write(machine, "old = true\n")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := p.computer().Write(machine); err == nil {
		t.Fatal("the write went through a folder that refuses it")
	}
	if text, _ := os.ReadFile(machine); string(text) != "old = true\n" {
		t.Errorf("the machine file holds %q", text)
	}
}

// Dev pods get the dev bot's key file, the path its own secrets file names, and never the checkout's own (the landing bot's): a file or setting that cannot be
// read leaves the App key out; a project without the key names the checkout's own, as before.
func TestDevPodsGetTheDevBotsKeyFileNeverTheLandingBots(t *testing.T) {
	files := func(p *pc) map[string]string {
		machine := filepath.Join(t.TempDir(), "dev-pod.toml")
		if _, err := p.computer().Write(machine); err != nil {
			t.Fatal(err)
		}
		got, err := p.load(machine)
		if err != nil {
			t.Fatal(err)
		}
		return got.Files
	}
	p := newPC(t, botTable)
	p.write(filepath.Join(p.local, "example/bot.env"), "APP_KEY_PATH=/keys/dev-bot.pem\nOTHER=x\n")
	if got := files(p)["app_key"]; got != "/keys/dev-bot.pem" {
		t.Errorf("app_key is %q, want the dev bot's file", got)
	}
	for name, text := range map[string]string{"no setting": "OTHER=x\n", "unreadable": "not a dotenv line\n"} {
		p.write(filepath.Join(p.local, "example/bot.env"), text)
		if got, ok := files(p)["app_key"]; ok {
			t.Errorf("%s: app_key is %q, want it left out (never %s)", name, got, p.values["APP_KEY_FILE"])
		}
	}
	os.Remove(filepath.Join(p.local, "example/bot.env"))
	if got, ok := files(p)["app_key"]; ok {
		t.Errorf("no file: app_key is %q, want it left out", got)
	}
	if got := files(newPC(t, devPodTable))["app_key"]; got != "/keys/app.pem" {
		t.Errorf("without the key: app_key is %q, want the checkout's own", got)
	}
}

// The word list is the file the global git setting names, else the project's own entry.
func TestTheWordListIsTheGitSettingsFileElseTheProjectsEntry(t *testing.T) {
	p := newPC(t, botTable)
	machine := filepath.Join(t.TempDir(), "dev-pod.toml")
	for want, git := range map[string]string{"/home/me/words.txt": "/home/me/words.txt", filepath.ToSlash(filepath.Join(p.local, "example/denylist.txt")): ""} {
		p.denylist = git
		if _, err := p.computer().Write(machine); err != nil {
			t.Fatal(err)
		}
		got, err := p.load(machine)
		if err != nil || got.Files["denylist"] != want {
			t.Errorf("git %q: word list %q (%v), want %q", git, got.Files["denylist"], err, want)
		}
	}
}

// The git setting's file moves the word list only: with no [dev_pod] table the file still names it, and where the project points its model credential at the
// same alias that credential stays the project's own file.
func TestTheGitWordListNeedsNoDevPodTableAndNeverMovesTheModelCredential(t *testing.T) {
	p := newPC(t, "")
	p.denylist = "/lists/words.txt"
	text, err := p.computer().Text()
	if err != nil || !strings.Contains(text, "/lists/words.txt") {
		t.Errorf("without a [dev_pod] table: %v %q", err, text)
	}
	p = newPC(t, "\n[dev_pod]\npaid_key = \"PAID_KEY\"\npaid_key_file = \"denylist\"\n[dev_pod.files]\ndenylist = \"project.env\"\n")
	p.denylist = "/lists/words.txt"
	text, err = p.computer().Text()
	if err != nil || !strings.Contains(text, `paid_key_file = "`+filepath.ToSlash(filepath.Join(p.local, "project.env"))+`"`) || !strings.Contains(text, "/lists/words.txt") {
		t.Errorf("one alias for both: %v %q", err, text)
	}
}

// A project that names a model and no Claude token file gets the Factory's own login file in the base's logins folder, with or without a field; one that names a file keeps its own.
func TestAClaudeTokenWithNoFileIsTheFactorysLoginFile(t *testing.T) {
	for _, table := range []string{
		"\n[dev_pod]\nmodel = \"example-model\"\nclaude_token_field = \"token\"\n",
		"\n[dev_pod]\nmodel = \"example-model\"\n",
	} {
		p := newPC(t, table)
		text, err := p.computer().Text()
		if err != nil {
			t.Fatal(err)
		}
		logins, _ := p.where.System().Logins()
		if want := `claude_token_file = "` + filepath.ToSlash(filepath.Join(logins, cibox.DefaultClaudeTokenFile)) + `"`; !strings.Contains(text, want) {
			t.Errorf("want %s in:\n%s", want, text)
		}
	}
	{
		own := newPC(t, devPodTable)
		got, err := own.computer().Text()
		if err != nil || !strings.Contains(got, filepath.ToSlash(filepath.Join(own.local, "example/claude.json"))) {
			t.Errorf("a named file: %v\n%s", err, got)
		}
	}
}

// boxTarget is a box file entry that leaves out all an entry may leave out, but for one secret file of its own.
const boxTarget = `
[[dev_pod.targets]]
name = "account"
address = "localhost"
port = 22
user = "account"
host_key = "ssh-ed25519 AAAAexample"
os = "linux"
folder = "/home/account"
[[dev_pod.targets.secret_files]]
path = "secrets"
keys = ["FIRST_KEY"]
file = "/home/account/first.env"
`

const addition = `[[targets]]
name = "account"
[[targets.secret_files]]
path = "settings"
file = "/home/account/second.env"
`

// The box file's entry is written with the secret files the extra file adds after its own, beside the extra file's full entries and other tables. Without the
// extra file one line says so and the box file's entry is written alone.
func TestABoxFilesTargetIsWrittenWithWhatTheExtraFileAdds(t *testing.T) {
	p := newPC(t, devPodTable+boxTarget)
	p.write(filepath.Join(p.local, "example/account.toml"), addition+strings.Replace(account, `name = "account"`, `name = "other"`, 1)+"[report]\nbroker = \"nats://100.64.0.9:4222\"\ndriver_credentials_file = \"/keys/driver.json\"\n")
	os.Remove(filepath.Join(p.folder, "driver.json")) // so the machine's own keys give no [report], and the extra file's is the only one
	var said []string
	computer := p.computer()
	computer.Say = func(line string) { said = append(said, line) }
	machine := filepath.Join(t.TempDir(), "dev-pod.toml")
	if _, err := computer.Write(machine); err != nil {
		t.Fatal(err)
	}
	got, err := p.load(machine)
	if err != nil || len(got.Targets) != 2 || got.Targets[0].Name != "account" || got.Targets[1].Name != "other" || len(said) != 0 {
		t.Fatalf("%v, said %q, %+v", err, said, got.Targets)
	}
	if got.Report == nil || got.Report.Broker != "nats://100.64.0.9:4222" {
		t.Errorf("the extra file's other table: %+v", got.Report)
	}
	if files := got.Targets[0].SecretFiles; len(files) != 2 || files[0].File != "/home/account/first.env" || files[1].File != "/home/account/second.env" {
		t.Errorf("secret files %+v", files)
	}

	os.Remove(filepath.Join(p.local, "example/account.toml"))
	if _, err := computer.Write(machine); err != nil {
		t.Fatal(err)
	}
	got, err = p.load(machine)
	if err != nil || len(got.Targets) != 1 || len(got.Targets[0].SecretFiles) != 1 {
		t.Fatalf("without the extra file: %v, %+v", err, got.Targets)
	}
	if len(said) != 1 || !strings.Contains(said[0], "account.toml is missing") {
		t.Errorf("said %q", said)
	}
}

// Targets dev-pod would refuse, and an addition with more than secret files, leave the old machine file as it was; the line names the entry and the key and no
// value.
func TestARefusedTargetLeavesTheOldFileAndShowsNoValue(t *testing.T) {
	for name, c := range map[string]struct{ box, extra, want string }{
		"an addition's other key":   {boxTarget, addition[:strings.Index(addition, "[[targets.")] + "user = \"sentinel\"\n", "the target account: user "},
		"no entry of that name":     {"", addition, "the target account: address "},
		"an unknown [files] name":   {boxTarget, strings.Replace(addition, `"settings"`, `"sentinel"`, 1), "the target account: secret_files.path "},
		"a set value":               {boxTarget, addition + "set = { \"sentinel key\" = \"sentinel\" }\n", "the target account: secret_files.set "},
		"an unknown key":            {"", account + "extra_free = \"sentinel\"\n", "the target account: extra_free "},
		"a value of the wrong type": {"", strings.Replace(account, "port = 22", `port = "sentinel"`, 1), "the target account: port "},
		"a box entry not complete":  {boxTarget + "[[dev_pod.targets]]\nname = \"second\"\n", "", "the target second: address "},
	} {
		p := newPC(t, devPodTable+c.box)
		p.write(filepath.Join(p.local, "example/account.toml"), c.extra)
		machine := filepath.Join(t.TempDir(), "dev-pod.toml")
		p.write(machine, "old = true\n")
		_, err := p.computer().Write(machine)
		var refused devpodsettings.Refused
		if !errors.As(err, &refused) || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "sentinel") || strings.Contains(err.Error(), "\n") {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if text, _ := os.ReadFile(machine); string(text) != "old = true\n" {
			t.Errorf("%s: the old file is now %q", name, text)
		}
	}
}
