package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

const good = `
ssh_key_file = "~/.ssh/dev-pod"
pool_ssh_key_file = "/keys/pool"
work_user = "agent"
wait_minutes = 10
idle_minutes = 30
repos = ["/home/agent/work/main"]
idle_ignore = ["bash", "sshd", "tmux:"]
setup_seconds = 600
update_seconds = 300
[commands]
setup = "git clone ..."
[commands.update]
claude = "npm update"
[[secret_files]]
env = "TOKEN"
file = "/home/agent/.secrets/token"
[pool]
url = "nats://broker.example:4222"
credentials_file = "/c/agent.json"
monitor_credentials_file = "/c/monitor.json"
`

// The project's file is refused for an unknown key, a work user of root, a repository or secret file path that is not a
// plain absolute one, a harness that does not exist and a missing value; the good file loads.
func TestTheProjectFileIsHeldToItsRules(t *testing.T) {
	isolateConfigFolder(t)
	load := func(text string) error {
		path := filepath.Join(t.TempDir(), "dev-pod.toml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := config.Load(config.Source{Project: path})
		return err
	}
	if err := load(good); err != nil {
		t.Fatal(err)
	}
	const report = "\n[report]\nbroker = \"nats://100.64.0.1:4222\"\ndriver_credentials_file = \"~/driver.json\"\nkind = \"dev-pod\"\nstatus = \"echo '{}'\"\n"
	if err := load(good + report); err != nil {
		t.Fatal(err)
	}
	withUsage := filepath.Join(t.TempDir(), "usage.toml")
	if err := os.WriteFile(withUsage, []byte(good+report+"usage = \"model-use usage\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := config.Load(config.Source{Project: withUsage}); err != nil || c.Report == nil || c.Report.Usage != "model-use usage" {
		t.Errorf("[report] usage: %+v, %v", c.Report, err)
	}
	const needs = "\n[needs_you]\nfile = \"/etc/needs-you.toml\"\nevery_seconds = 60\ntimeout_seconds = 120\nkeep_hours = 12\n"
	if err := load(good + report + needs); err != nil {
		t.Fatal(err)
	}
	const progress = "\n[progress]\nspool = \"/var/spool/progress\"\n"
	if err := load(good + report + progress + "gitleaks = \"/usr/local/bin/gitleaks\"\n"); err != nil {
		t.Fatal(err)
	}
	for want, text := range map[string]string{
		"progress.spool":            good + report + strings.Replace(progress, "/var/spool/progress", "spool", 1),
		"progress.gitleaks":         good + report + progress + "gitleaks = \"../g\"\n",
		"every_seconds is needed":   good + report + strings.Replace(needs, "every_seconds = 60", "every_seconds = 5", 1),
		"timeout_seconds is needed": good + report + strings.Replace(needs, "timeout_seconds = 120", "timeout_seconds = 60", 1),
		"keep_hours is needed":      good + report + strings.Replace(needs, "keep_hours = 12", "keep_hours = 0", 1),
		"needs_you.file":            good + report + strings.Replace(needs, "/etc/needs-you.toml", "etc/x", 1),
		"unknown key":               good + "\nextra = 1\n",
		"report.kind is needed":     good + strings.Replace(report, `kind = "dev-pod"`, "", 1),
		"report.kind is a kind":     good + strings.Replace(report, `"dev-pod"`, `"Dev.Pod"`, 1),
		"report.cistore":            good + report + "cistore = \"bin/cistore\"\n",
		"never root":                strings.Replace(good, `work_user = "agent"`, `work_user = "root"`, 1),
		"absolute plain path":       strings.Replace(good, "/home/agent/work/main", "work/../main", 1),
		"used twice":                good + "[[secret_files]]\nenv = \"TOKEN\"\nfile = \"/x/y\"\n",
		"not a harness":             strings.Replace(good, "claude = ", "emacs = ", 1),
		"idle_minutes is needed":    strings.Replace(good, "idle_minutes = 30", "", 1),
		"not a program name":        strings.Replace(good, `"sshd"`, `"a b"`, 1),
		"is not in idle_ignore":     strings.Replace(good, "setup_seconds", "idle_ignore_children = [\"hc\"]\nsetup_seconds", 1),
	} {
		if err := load(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	// A leftover [commands.update.pi] is one warning naming the table, and the file loads without it.
	path := filepath.Join(t.TempDir(), "dev-pod.toml")
	if err := os.WriteFile(path, []byte(strings.Replace(good, `claude = "npm update"`, "claude = \"npm update\"\npi = \"npm update\"", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(config.Source{Project: path})
	if err != nil || len(c.Notes) != 1 || !strings.Contains(c.Notes[0], "warning: ") || !strings.Contains(c.Notes[0], "[commands.update.pi]") || c.Commands.Update["claude"] == "" {
		t.Errorf("a leftover [commands.update.pi]: %v, notes %q", err, c.Notes)
	}
	// The same leftover written as a table of its own is the same one warning.
	if err := os.WriteFile(path, []byte(good+"\n[commands.update.pi]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = config.Load(config.Source{Project: path})
	if err != nil || len(c.Notes) != 1 || !strings.Contains(c.Notes[0], "[commands.update.pi]") || c.Commands.Update["claude"] == "" {
		t.Errorf("a leftover [commands.update.pi] table: %v, notes %q", err, c.Notes)
	}
}

// A project file without [commands] setup loads (the product's own setup hook makes the pod ready), one without setup_seconds
// does not, and its clone_from is read and held to the form owner/name.
func TestTheProjectFileNeedsNoSetupCommandAndReadsWhereAClonesComesFrom(t *testing.T) {
	isolateConfigFolder(t)
	load := func(text string) (config.Config, error) {
		path := filepath.Join(t.TempDir(), "dev-pod.toml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return config.Load(config.Source{Project: path})
	}
	noSetup := strings.Replace(good, `setup = "git clone ..."`, "", 1)
	if c, err := load("clone_from = { alpha = \"team/alpha\" }\n" + noSetup); err != nil || c.Commands.Setup != "" || c.CloneFrom["alpha"] != "team/alpha" {
		t.Fatalf("no setup: %+v, %v", c.Commands, err)
	}
	if _, err := load(strings.Replace(noSetup, "setup_seconds = 600", "", 1)); err == nil || !strings.Contains(err.Error(), "setup_seconds is needed") {
		t.Errorf("no setup_seconds: %v", err)
	}
	for _, bad := range []string{`{ alpha = "alpha" }`, `{ alpha = "https://x/y/z" }`, `{ alpha = "a/b/c" }`, `{ "a b" = "o/n" }`} {
		if _, err := load("clone_from = " + bad + "\n" + good); err == nil || !strings.Contains(err.Error(), "clone_from") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
