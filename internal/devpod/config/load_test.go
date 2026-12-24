package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

// isolateConfigFolder points the user config folder at an empty one, so the default machine file is not this machine's,
// and returns that folder (on a Mac it is under HOME, not HOME itself).
func isolateConfigFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, v := range []string{"AppData", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(v, dir)
	}
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func write(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The machine's facts, as `good` holds them.
const machineFacts = `
ssh_key_file = "~/.ssh/dev-pod"
pool_ssh_key_file = "/keys/pool"
[pool]
url = "nats://broker.example:4222"
credentials_file = "/c/agent.json"
monitor_credentials_file = "/c/monitor.json"
`

// withoutMachineFacts is `good` as a project file that leaves the machine's keys to the machine file.
func withoutMachineFacts() string {
	text := good
	for _, drop := range []string{"ssh_key_file = \"~/.ssh/dev-pod\"\n", "pool_ssh_key_file = \"/keys/pool\"\n"} {
		text = strings.Replace(text, drop, "", 1)
	}
	return text[:strings.Index(text, "[pool]")]
}

// A project file with no machine facts and a machine file load to what the one file of today loaded to; the machine file
// is found at the default path when --machine is not given.
func TestAMachineFileCompletesTheProjectFile(t *testing.T) {
	dir := isolateConfigFolder(t)
	whole := write(t, dir, "whole.toml", good)
	want, err := config.Load(config.Source{Project: whole})
	if err != nil {
		t.Fatal(err)
	}
	project := write(t, dir, "project.toml", withoutMachineFacts())
	machine := write(t, dir, "machine.toml", machineFacts)
	got, err := config.Load(config.Source{Project: project, Machine: machine})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("explicit machine file: %v\n got  %+v\n want %+v", err, got, want)
	}
	def := write(t, dir, "efiongs-fomo/dev-pod.toml", machineFacts)
	if got, err = config.Load(config.Source{Project: project}); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("default machine file %s: %v", def, err)
	}
}

// A key in both files, a missing machine file the project needs, an unknown machine key and half a [report] are refused,
// naming the key or the file.
func TestTheTwoFilesAreHeldToTheirRules(t *testing.T) {
	dir := isolateConfigFolder(t)
	project := write(t, dir, "project.toml", withoutMachineFacts())
	missing := filepath.Join(dir, "absent.toml")
	both := write(t, dir, "both.toml", good) // holds the machine's keys itself
	const report = "\n[report]\nkind = \"dev-pod\"\n"
	reporting := write(t, dir, "reporting.toml", withoutMachineFacts()+report)
	for name, tc := range map[string]struct {
		src  config.Source
		want string
	}{
		"a key in both":        {config.Source{Project: both, Machine: write(t, dir, "m1.toml", "ssh_key_file = \"x\"\n")}, "ssh_key_file is in both"},
		"a table key in both":  {config.Source{Project: both, Machine: write(t, dir, "m2.toml", "[pool]\nurl = \"nats://other\"\n")}, "pool.url is in both"},
		"no machine file":      {config.Source{Project: project}, "absent"},
		"a named missing file": {config.Source{Project: both, Machine: missing}, missing},
		"an unknown key":       {config.Source{Project: project, Machine: write(t, dir, "m3.toml", "repos = [\"/x\"]\n"+machineFacts)}, "unknown key repos"},
		"half a report":        {config.Source{Project: reporting, Machine: write(t, dir, "m4.toml", machineFacts+"[report]\nbroker = \"nats://b\"\n")}, "report.driver_credentials_file is needed"},
	} {
		if name == "no machine file" {
			tc.want = filepath.Join(dir, "efiongs-fomo", "dev-pod.toml")
		}
		if _, err := config.Load(tc.src); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, err)
		}
	}
}

// Without a report broker, [needs_you] and [progress] are skipped with one line instead of refused; with one they stay.
func TestWithoutAReportBrokerTheirDependentsAreSkipped(t *testing.T) {
	dir := isolateConfigFolder(t)
	text := withoutMachineFacts() + "[report]\nkind = \"dev-pod\"\n[progress]\nspool = \"/var/spool/progress\"\n[needs_you]\nfile = \"/etc/n.toml\"\nevery_seconds = 60\ntimeout_seconds = 120\nkeep_hours = 12\n"
	project := write(t, dir, "project.toml", text)
	c, err := config.Load(config.Source{Project: project, Machine: write(t, dir, "plain.toml", machineFacts)})
	if err != nil || c.Report != nil || c.Progress != nil || c.NeedsYou != nil || len(c.Notes) != 1 {
		t.Fatalf("no broker: %v, %+v, notes %q", err, c, c.Notes)
	}
	reporting := machineFacts + "[report]\nbroker = \"nats://100.64.0.1:4222\"\ndriver_credentials_file = \"~/d.json\"\n"
	c, err = config.Load(config.Source{Project: project, Machine: write(t, dir, "report.toml", reporting)})
	if err != nil || c.Report == nil || c.Report.Broker == "" || c.Progress == nil || c.NeedsYou == nil || len(c.Notes) != 0 {
		t.Fatalf("broker: %v, %+v", err, c)
	}
}

// --idle-minutes is idle_minutes for the one load; the file keeps its own.
func TestIdleMinutesOverridesTheFilesForOneLoad(t *testing.T) {
	dir := isolateConfigFolder(t)
	project := write(t, dir, "project.toml", good)
	c, err := config.Load(config.Source{Project: project, IdleMinutes: 45})
	if err != nil || c.IdleMinutes != 45 || c.Idle().Minutes() != 45 {
		t.Fatalf("override: %v, %d", err, c.IdleMinutes)
	}
	if c, err = config.Load(config.Source{Project: project}); err != nil || c.IdleMinutes != 30 {
		t.Fatalf("the file's own: %v, %d", err, c.IdleMinutes)
	}
}

// With no --config, the file is the one factory.toml's [dev_pod] config names, a path from the folder holding factory.toml.
func TestTheProjectFileIsFoundThroughFactoryToml(t *testing.T) {
	isolateConfigFolder(t)
	root := t.TempDir()
	write(t, root, "ci/dev-pod.toml", good)
	write(t, root, "factory.toml", "[agents]\npackage = \"main\"\n[dev_pod]\nconfig = \"ci/dev-pod.toml\"\n")
	t.Chdir(filepath.Join(root, "ci"))
	if c, err := config.Load(config.Source{}); err != nil || c.WorkUser != "agent" {
		t.Fatalf("found: %v", err)
	}
	write(t, root, "factory.toml", "[agents]\npackage = \"main\"\n")
	if _, err := config.Load(config.Source{}); err == nil || !strings.Contains(err.Error(), "[dev_pod] config") {
		t.Errorf("no [dev_pod]: %v", err)
	}
	write(t, root, "factory.toml", "[dev_pod]\nconfig = \"../x.toml\"\n")
	if _, err := config.Load(config.Source{}); err == nil || !strings.Contains(err.Error(), "inside it") {
		t.Errorf("outside the root: %v", err)
	}
}

// [session] takes the project's note and, for a project that still starts its own launcher, a command and the prompt's file
// (absolute plain paths on the pod, the file only with a command); the project's file found through factory.toml says which
// [dev_pod] config found it, which names the clone the session starts in.
func TestSessionKeysAreValidatedAndTheFoundProjectFileIsNamed(t *testing.T) {
	dir := isolateConfigFolder(t)
	for table, want := range map[string]string{
		"[session]\nnote = 'n'\ncommand = '/home/agent/bin/own'\nprompt_file = '/home/agent/p.txt'\n": "",
		"[session]\ncommand = 'own'\n":                   "session.command is an absolute plain path",
		"[session]\ncommand = '/home/agent/../x'\n":      "session.command is an absolute plain path",
		"[session]\nprompt_file = '/home/agent/p.txt'\n": "session.prompt_file needs session.command",
	} {
		_, err := config.Load(config.Source{Project: write(t, dir, "p.toml", good+table)})
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", table, err)
		}
	}
	write(t, dir, "repo/factory.toml", "[dev_pod]\nconfig = 'ci/dev-pod.toml'\n")
	write(t, dir, "repo/ci/dev-pod.toml", good)
	t.Chdir(filepath.Join(dir, "repo", "ci"))
	if c, err := config.Load(config.Source{}); err != nil || c.ProjectConfig != "ci/dev-pod.toml" {
		t.Errorf("found through factory.toml: %q, %v", c.ProjectConfig, err)
	}
	if c, err := config.Load(config.Source{Project: filepath.Join(dir, "repo", "ci", "dev-pod.toml")}); err != nil || c.ProjectConfig != "" {
		t.Errorf("given with --config: %q, %v", c.ProjectConfig, err)
	}
}

// A project file of today's form (every machine key in it) loads as it did when a machine file sits at the default path:
// that file is skipped with one note. A machine file named by --machine keeps the rule that a key in both is refused.
func TestADefaultMachineFileDoesNotBreakTodaysProjectFile(t *testing.T) {
	dir := isolateConfigFolder(t)
	whole := write(t, dir, "whole.toml", good)
	want, err := config.Load(config.Source{Project: whole})
	if err != nil {
		t.Fatal(err)
	}
	def := write(t, dir, "efiongs-fomo/dev-pod.toml", machineFacts)
	got, err := config.Load(config.Source{Project: whole})
	if err != nil || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], def) {
		t.Fatalf("%v, notes %q", err, got.Notes)
	}
	got.Notes = nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if _, err := config.Load(config.Source{Project: whole, Machine: def}); err == nil || !strings.Contains(err.Error(), "is in both") {
		t.Errorf("--machine: %v", err)
	}
}

// A machine file's [files] adds its names to the project's: the project's other names stay.
func TestAMachineFilesTableAddsToTheProjectsNames(t *testing.T) {
	dir := isolateConfigFolder(t)
	project := write(t, dir, "project.toml", withoutMachineFacts()+"[files]\nsettings = \"/example/settings.env\"\n")
	machine := write(t, dir, "machine.toml", machineFacts+"[files]\ndenylist = \"/lists/words.txt\"\n")
	got, err := config.Load(config.Source{Project: project, Machine: machine})
	if err != nil || got.Files["settings"] != "/example/settings.env" || got.Files["denylist"] != "/lists/words.txt" {
		t.Errorf("%v, files %v", err, got.Files)
	}
}
