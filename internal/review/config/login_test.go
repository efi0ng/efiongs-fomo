package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// Claim: an https repo_url needs no deploy key, no [pool] and no ssh_key_file; an ssh one still needs the key's variable,
// and a half-given [pool] is refused.
func TestAnHttpsConfigNeedsNoDeployKeyPoolOrSSHKeyButAnSSHOneNeedsTheKey(t *testing.T) {
	c := sessionConfig()
	c.DeployKeyEnv, c.SSHKeyFile, c.Pool, c.Git.RepoURL = "", "", config.Pool{}, "https://example.com/o/r.git"
	if err := c.ValidateSession(); err != nil {
		t.Fatalf("an https config was refused: %v", err)
	}
	c.Git.RepoURL = "git@example.com:o/r.git"
	if err := c.ValidateSession(); err == nil || !strings.Contains(err.Error(), "deploy_key_env") {
		t.Errorf("an ssh config without a deploy key: %v", err)
	}
	c = sessionConfig()
	c.Pool.CredentialsFile = ""
	if err := c.ValidateSession(); err == nil || !strings.Contains(err.Error(), "pool.url") {
		t.Errorf("a half [pool]: %v", err)
	}
}

// Claim 2 and 5: the pool login comes from the folder's files; the config may then hold neither [pool] nor
// ssh_key_file; a missing file is named; a computer's own ssh key wins over the named file and is enough alone; a
// relative record_dir becomes the caller's folder's.
func TestThePoolLoginComesFromTheFolderOrTheConfigNeverBothAndAMissingFileIsNamed(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("pod-pool.toml", "prefix = \"x-\"\n[broker]\nurl = \"nats://broker:4222\"\n")
	write("agent.json", "{}")
	c := sessionConfig()
	c.SSHKeyFile, c.Pool = "", config.Pool{}
	if _, err := c.Login(dir); err == nil || !strings.Contains(err.Error(), "agent_ssh_key") {
		t.Fatalf("a missing key file: %v", err)
	}
	write("agent_ssh_key", "key")
	got, err := c.Login(dir)
	if want := (config.Login{URL: "nats://broker:4222", CredentialsFile: filepath.Join(dir, "agent.json"), SSHKeyFile: filepath.Join(dir, "agent_ssh_key")}); err != nil || got != want {
		t.Fatalf("login %+v, %v", got, err)
	}
	podKey := func(want string) {
		t.Helper()
		if key, err := computers.PodKey(got.SSHKeyFile); err != nil || string(key) != want {
			t.Errorf("the pod key is %q (%v), want %q", key, err, want)
		}
	}
	podKey("key") // the server and a product box have the named file alone
	write(computers.SSHKeyFile, "own")
	podKey("own")
	if err := os.Remove(filepath.Join(dir, "agent_ssh_key")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Login(dir); err != nil {
		t.Errorf("a computer with its own key alone: %v", err)
	}
	podKey("own")
	if _, err := sessionConfig().Login(dir); err == nil || !strings.Contains(err.Error(), "leave out") {
		t.Errorf("a folder and the config's own login: %v", err)
	}
	if _, err := c.Login(""); err == nil {
		t.Error("no login at all was accepted")
	}
	t.Chdir(dir)
	c.RecordDir = "records"
	if c, err = c.WithAbsRecordDir(); err != nil || !filepath.IsAbs(c.RecordDir) || filepath.Base(c.RecordDir) != "records" {
		t.Errorf("record_dir %q, %v", c.RecordDir, err)
	}
}

// Claim 8: a config without [model_login] is the key route as before; the table is valid only with the subject the broker
// exports, and an older review refuses it as an unknown key.
func TestTheModelLoginTableIsOptionalAndNamesTheBrokersSubject(t *testing.T) {
	c := sessionConfig()
	if c.ModelLogin.Set() || c.ValidateSession() != nil {
		t.Fatalf("a config without the table: %v", c.ValidateSession())
	}
	c.ModelLogin.Subject = "models.login"
	if err := c.ValidateSession(); err != nil {
		t.Errorf("the subject the broker exports was refused: %v", err)
	}
	c.ModelLogin.Subject = "models.other"
	if err := c.ValidateSession(); err == nil || !strings.Contains(err.Error(), "model_login.subject") {
		t.Errorf("another subject: %v", err)
	}
	file := filepath.Join(t.TempDir(), "review.toml")
	if err := os.WriteFile(file, []byte("model = \"m\"\n[model_login]\nsubject = \"models.login\"\nbogus = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(file); err == nil || !strings.Contains(err.Error(), "model_login.bogus") {
		t.Errorf("an unknown key in the table: %v", err)
	}
}
