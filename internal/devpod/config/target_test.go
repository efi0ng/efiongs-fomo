package config_test

import (
	"path/filepath"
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

// A target's clone_from is read and held to owner/name, and its products come in one fixed order, by name.
func TestATargetsCloneAddressesAndProductOrder(t *testing.T) {
	dir := isolateConfigFolder(t)
	project := write(t, dir, "project.toml", withoutMachineFacts())
	load := func(text string) (config.Config, error) {
		return config.Load(config.Source{Project: project, Machine: write(t, dir, "machine.toml", known+machineFacts+text)})
	}
	text := strings.Replace(winTarget, `products = { alpha = 'C:\work\alpha' }`, `products = { zed = 'C:\work\zed', alpha = 'C:\work\alpha', mid = 'C:\work\mid' }
clone_from = { alpha = "team/alpha" }`, 1)
	c, err := load(text)
	if err != nil {
		t.Fatal(err)
	}
	tgt, _ := c.Target("acct")
	if got := strings.Join(tgt.ProductOrder(), ","); got != "alpha,mid,zed" || tgt.CloneFrom["alpha"] != "team/alpha" {
		t.Errorf("order %q, clone_from %v", got, tgt.CloneFrom)
	}
	for _, bad := range []string{`"team"`, `"team/alpha/x"`, `"git@host:team/alpha"`} {
		if _, err := load(strings.Replace(text, `"team/alpha"`, bad, 1)); err == nil || !strings.Contains(err.Error(), "targets[0]: clone_from") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

// A target logs in with its own key, else the machine's ssh_key_file; only when both are empty is it the Factory's keys/<target> file.
func TestATargetsKeyIsItsOwnThenTheMachinesThenTheFactorys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))
	t.Setenv("USERPROFILE", home)
	var c config.Config
	target := config.Target{Name: "acct"}
	own := config.Target{Name: "acct", KeyFile: "/k/own"}
	c.SSHKeyFile = "/k/machine"
	if got := c.TargetKey(own); got != "/k/own" {
		t.Errorf("a target with a key gets %q", got)
	}
	if got := c.TargetKey(target); got != "/k/machine" {
		t.Errorf("a target with no key gets %q", got)
	}
	c.SSHKeyFile = ""
	got := c.TargetKey(target)
	if dir := filepath.Dir(got); filepath.Base(dir) != "keys" || filepath.Base(got) != "acct" || !strings.HasPrefix(got, home) {
		t.Errorf("a target and a machine with no key get %q, want keys/acct in the Factory's folder", got)
	}
}

// A product the entry does not list has the clone folder <folder>/<repo> (a backslash on Windows); a listed one keeps its folder, and a
// name that would leave the folder is refused.
func TestAProductTheEntryDoesNotListHasItsFolderUnderTheTargets(t *testing.T) {
	win := config.Target{Name: "acct", OS: config.Windows, Folder: `C:\fomo`, Products: map[string]string{"alpha": `C:\work\alpha`}}
	lin := config.Target{Name: "acct", OS: config.Linux, Folder: "/home/u/fomo"}
	for _, c := range []struct {
		t    config.Target
		repo string
		want string
		ok   bool
	}{
		{win, "alpha", `C:\work\alpha`, true},
		{win, "efiongs-fomo", `C:\fomo\efiongs-fomo`, true},
		{lin, "efiongs-fomo", "/home/u/fomo/efiongs-fomo", true},
		{win, "..", "", false},
		{lin, "..", "", false},
		{lin, "a/b", "", false},
		{win, `a\b`, "", false},
		{lin, "", "", false},
	} {
		if got, ok := c.t.ProductDir(c.repo); ok != c.ok || ok && got != c.want {
			t.Errorf("%s ProductDir(%q) = %q, %v; want %q, %v", c.t.OS, c.repo, got, ok, c.want, c.ok)
		}
	}
	got, err := win.WithProducts([]string{"efiongs-fomo"})
	if err != nil || got.Products["efiongs-fomo"] != `C:\fomo\efiongs-fomo` || got.Products["alpha"] != `C:\work\alpha` {
		t.Errorf("WithProducts: %v, %v", got.Products, err)
	}
	if _, ok := win.Products["efiongs-fomo"]; ok {
		t.Error("WithProducts changed the entry it was given")
	}
	if _, err := lin.WithProducts([]string{".."}); err == nil || !strings.Contains(err.Error(), "has no folder in the target acct's entry") {
		t.Errorf("WithProducts(..): %v", err)
	}
}
