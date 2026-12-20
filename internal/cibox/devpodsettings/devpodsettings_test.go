package devpodsettings_test

import (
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
}

// newPC is a computer with a complete pool login (the log store's reports too) in its credentials folder, and the project's [dev_pod] table.
func newPC(t *testing.T, devPod string) *pc {
	t.Helper()
	b, err := cibox.Load(filepath.Join(boxtest.ProjectWith(t, boxtest.Text+devPod), "factory.toml"), ".")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	p := &pc{t: t, box: b, values: map[string]string{"APP_KEY_FILE": "/keys/app.pem"}}
	p.where = cibox.Where{Root: b.Root, Home: home, GOOS: "linux", Environ: []string{"XDG_CONFIG_HOME=" + filepath.Join(home, "cfg")}}
	p.local = cibox.LocalFolder(p.where)
	p.folder = b.Credentials(p.where)
	for name, text := range map[string]string{"agent.json": "x", "monitor.json": "x", "agent_ssh_key": "x", "driver.json": "x",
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
	return devpodsettings.Computer{Box: p.box, Where: p.where, Get: func(n string) string { return p.values[n] }}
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
	if got.Pool.URL != "nats://100.64.0.7:4222" || got.Pool.CredentialsFile != slash(filepath.Join(p.folder, "agent.json")) || got.PoolSSHKeyFile != slash(filepath.Join(p.folder, "agent_ssh_key")) ||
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
		t.Errorf("a project with no [dev_pod]: %v", err)
	}
}

// Nothing is written, and one line says why, for a pool login that is incomplete, a pool file that does not name the broker, and extra text that holds a key of
// its own, is not TOML or gives a table twice.
func TestTheFileIsRefusedForALoginOrExtraTextThatDoesNotFit(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*pc)
		want   string
	}{
		"no login":    {func(p *pc) { os.Remove(filepath.Join(p.folder, "agent.json")) }, "no pod pool login in " + "%FOLDER%" + " (agent.json): start the box first (ci-box start)"},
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
