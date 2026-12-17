package config_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/secretfiles"
)

const hostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFakeFakeFakeFakeFakeFakeFakeFakeFakeFakeFake"

const known = "known_hosts_file = \"/k/known_hosts\"\n"

const winTarget = `
[[targets]]
name = "acct"
address = "10.0.0.7"
port = 22
user = "worker"
host_key = "` + hostKey + `"
os = "windows"
folder = 'C:\fomo'
path_first = ['C:\tools\bin']
products = { alpha = 'C:\work\alpha' }
[[targets.secret_files]]
env = "ACCOUNT_LOGIN"
file = 'C:\fomo\login.env'
`

// Claim 10 and the machine file's rules: a target is the machine file's only (a project file with [[targets]] is refused), its
// own secret files are in the target and never among the project's, so what `up` builds for a pod never holds them, and a target
// is held to the rules of its system: a host key, an os, absolute plain paths of that system.
func TestATargetIsTheMachineFilesAndItsOwnSecretFilesNeverReachAPod(t *testing.T) {
	dir := isolateConfigFolder(t)
	project := write(t, dir, "project.toml", withoutMachineFacts()+"[[secret_files]]\nenv = \"POD_TOKEN\"\nfile = \"/home/agent/.pod\"\n")
	c, err := config.Load(config.Source{Project: project, Machine: write(t, dir, "machine.toml", known+machineFacts+winTarget)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Target("acct")
	if err != nil || !got.Windows() || got.Products["alpha"] != `C:\work\alpha` || len(got.SecretFiles) != 1 {
		t.Fatalf("the target: %+v, %v", got, err)
	}
	env := map[string]string{"TOKEN": "good-text", "POD_TOKEN": "pod-text", "ACCOUNT_LOGIN": "account-text"}
	files, _, err := secretfiles.Build(c, func(k string) string { return env[k] })
	if err != nil || len(files) != 2 || files[1].Path != "/home/agent/.pod" || strings.Contains(files[0].Text+files[1].Text, "account") {
		t.Errorf("what a pod is given: %+v, %v", files, err)
	}
	if _, err := c.Target("other"); err == nil {
		t.Error("a target that is not in the machine file was found")
	}
	if _, err := config.Load(config.Source{Project: write(t, dir, "p2.toml", withoutMachineFacts()+winTarget), Machine: write(t, dir, "m2.toml", machineFacts)}); err == nil || !strings.Contains(err.Error(), "unknown key targets") {
		t.Errorf("a project file with a target: %v", err)
	}
	for name, change := range map[string][2]string{
		"an os that is none":            {`os = "windows"`, `os = "macos"`},
		"a host key that is not one":    {`host_key = "` + hostKey + `"`, `host_key = "trust me"`},
		"a Windows path with no drive":  {`folder = 'C:\fomo'`, `folder = '/fomo'`},
		"a clone with a trailing slash": {`alpha = 'C:\work\alpha'`, `alpha = 'C:\work\alpha\'`},
		"a secret file at a pod path":   {`file = 'C:\fomo\login.env'`, `file = "/home/agent/login.env"`},
		"no port":                       {`port = 22`, ``},
	} {
		text := strings.Replace(known+machineFacts+winTarget, change[0], change[1], 1)
		if _, err := config.Load(config.Source{Project: project, Machine: write(t, dir, "bad.toml", text)}); err == nil || !strings.Contains(err.Error(), "targets[0]") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
