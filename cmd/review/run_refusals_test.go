package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

const modelSentinel = "sk-SENTINEL-from-a-secrets-file-0003"

const reviewToml = `harness = "opencode"
model = "m"
model_key_env = "TEST_MODEL_KEY"
wait_minutes = 1
renew_minutes = 1
model_cap_usd = %s
pod_cap_usd = 0.5
work_dir = "/work"
base_branch = "main"
record_dir = "records"
[git]
repo_url = "https://example.com/o/r.git"
author_name = "a"
author_email = "a@example.com"
[commands]
setup = "s"
install = "i"
check = "c"
run = "r"
report = "p"
[limits]
setup_seconds = 1
install_seconds = 1
harness_seconds = 600
test_seconds = 1
triage_seconds = 1
[[tests]]
dir = "t"
command = "c"
format = "pytest"
`

// refusalRig is a working repository (origin has main, with the review file) and a pool login folder, plus the model key
// in a secrets file that the repository's .env names.
type refusalRig struct {
	work, login, prompt string
	args                func(config, head string) []string
}

func newRefusalRig(t *testing.T) *refusalRig {
	t.Helper()
	root := t.TempDir()
	r := &refusalRig{work: filepath.Join(root, "work"), login: filepath.Join(root, "login"), prompt: filepath.Join(root, "prompt.md")}
	git(t, root, "init", "-q", "--bare", "-b", "main", filepath.Join(root, "origin.git"))
	git(t, root, "init", "-q", "-b", "main", r.work)
	git(t, r.work, "remote", "add", "origin", filepath.Join(root, "origin.git"))
	secrets := filepath.Join(root, "secrets.env")
	for path, text := range map[string]string{
		filepath.Join(r.work, "review.toml"): strings.Replace(reviewToml, "%s", "2", 1),
		filepath.Join(r.work, ".env"):        "SECRETS_FILES=" + secrets + "\n",
		secrets:                              "TEST_MODEL_KEY=" + modelSentinel + "\n",
		r.prompt:                             "p",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, r.work, "add", "review.toml")
	git(t, r.work, "commit", "-q", "-m", "base")
	git(t, r.work, "push", "-q", "origin", "main")
	git(t, r.work, "fetch", "-q", "origin")
	git(t, r.work, "checkout", "-q", "-b", "wip/x")
	if err := os.Mkdir(r.login, 0o700); err != nil {
		t.Fatal(err)
	}
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"pod-pool.toml": []byte("[broker]\nurl = \"nats://127.0.0.1:1\"\n"), "agent_ssh_key": pem.EncodeToMemory(block)} {
		if err := os.WriteFile(filepath.Join(r.login, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.args = func(config, head string) []string {
		return []string{"run", "--config", config, "--plan", "p", "--branch", "wip/x", "--head", head, "--prompt", r.prompt, "--triage-prompt", r.prompt,
			"--result", filepath.Join(root, "result.json"), "--pool-login", r.login}
	}
	t.Chdir(r.work) // the working repository; its .env names the secrets file
	t.Setenv("TEST_MODEL_KEY", "")
	return r
}

// Claim 2, 3 and 4: before any lease (the broker at the login's address is never reached) a missing login file, a head
// origin lacks, and caps above the base branch's are each refused with exit 3, naming what is wrong; the model key comes
// from the secrets file and is nowhere in what is printed.
func TestRunRefusesBeforeAnyLeaseAndNeverPrintsTheKey(t *testing.T) {
	r := newRefusalRig(t)
	head := func() string {
		out, err := exec.Command("git", "-C", r.work, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}()
	refused := func(t *testing.T, want string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := runMain(r.args("review.toml", head), &out, &errs)
		if code != 3 || !strings.Contains(errs.String(), want) || strings.Contains(errs.String()+out.String(), modelSentinel) {
			t.Fatalf("exit %d, want 3 with %q: %s", code, want, errs.String())
		}
	}
	t.Run("missing login file", func(t *testing.T) { refused(t, "lacks agent.json") })
	if err := os.WriteFile(filepath.Join(r.login, "agent.json"), []byte(`{"user":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("unpushed head", func(t *testing.T) { refused(t, "origin has no branch wip/x") })
	git(t, r.work, "push", "-q", "origin", "wip/x")
	if err := os.WriteFile(filepath.Join(r.work, "review.toml"), []byte(strings.Replace(reviewToml, "%s", "3", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("raised caps", func(t *testing.T) { refused(t, "model_cap_usd is 3, above 2") })
}

// Claim 3: the model key and an ssh config's deploy key come from the environment, else the settings checkout's
// secrets files, the deploy key else --deploy-key-file; a key found nowhere is refused by its variable's name.
func TestKeysComeFromTheEnvironmentThenSecretsFilesThenTheDeployKeyFile(t *testing.T) {
	r := newRefusalRig(t)
	secrets := filepath.Join(filepath.Dir(r.work), "secrets.env")
	if err := os.WriteFile(secrets, []byte("TEST_MODEL_KEY="+modelSentinel+"\nTEST_DEPLOY_KEY=deploy-from-secrets\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{ModelKeyEnv: "TEST_MODEL_KEY", DeployKeyEnv: "TEST_DEPLOY_KEY", Git: config.Git{RepoURL: "git@example.com:o/r.git"}}
	model, deploy, err := request{settingsFrom: r.work}.keys(cfg)
	if err != nil || model != modelSentinel || deploy != "deploy-from-secrets" {
		t.Fatalf("from the secrets file: %q %q %v", model, deploy, err)
	}
	t.Setenv("TEST_DEPLOY_KEY", "deploy-from-env")
	if _, deploy, _ = (request{settingsFrom: r.work}).keys(cfg); deploy != "deploy-from-env" {
		t.Errorf("the environment did not win: %q", deploy)
	}
	t.Setenv("TEST_DEPLOY_KEY", "")
	if err := os.WriteFile(secrets, []byte("TEST_MODEL_KEY=m\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(r.work, "deploy.key")
	if err := os.WriteFile(file, []byte("deploy-from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, deploy, _ = (request{settingsFrom: r.work, deployKeyFile: file}).keys(cfg); strings.TrimSpace(deploy) != "deploy-from-file" {
		t.Errorf("the deploy key file was not used: %q", deploy)
	}
	if _, _, err = (request{settingsFrom: r.work}).keys(cfg); err == nil || !strings.Contains(err.Error(), "TEST_DEPLOY_KEY") {
		t.Errorf("a missing deploy key: %v", err)
	}
	// the model login: no paid key is needed (the subscription is the route); without the table a missing key is still refused
	t.Setenv("SECRETS_FILES", filepath.Join(r.work, "none.env"))
	keyless := config.Config{ModelKeyEnv: "TEST_NO_SUCH_KEY", Git: config.Git{RepoURL: "https://example.com/o/r.git"}}
	if _, _, err = (request{settingsFrom: r.work}).keys(keyless); err == nil || !strings.Contains(err.Error(), "TEST_NO_SUCH_KEY") {
		t.Errorf("a config with no [model_login] and no key: %v", err)
	}
	keyless.ModelLogin.Subject = "models.login"
	if model, _, err = (request{settingsFrom: r.work}).keys(keyless); err != nil || model != "" {
		t.Errorf("a [model_login] config with no paid key: %q %v", model, err)
	}
}

// A config without [github] cannot take --pr, and --host-package takes an exact version, not a range, on both commands: a usage
// error before anything is read or leased.
func TestPRNeedsTheConfigsGitHubTable(t *testing.T) {
	r := newRefusalRig(t)
	var out, errs bytes.Buffer
	session := []string{"session", "--config", "review.toml", "--plan", "p", "--branch", "wip/x", "--head", "0123456", "--prompt", r.prompt, "--result", "r.json", "--pool-login", r.login}
	for name, base := range map[string][]string{"run": r.args("review.toml", "0123456"), "session": session} {
		for _, bad := range []string{"^1.2.3", ">=1.0.0", "main"} {
			out.Reset()
			errs.Reset()
			if code := runMain(append(base, "--host-package", bad), &out, &errs); code != 2 || !strings.Contains(errs.String(), "--host-package") || !strings.Contains(errs.String(), bad) {
				t.Errorf("%s --host-package %q: exit %d: %s", name, bad, code, errs.String())
			}
		}
	}
	out.Reset()
	errs.Reset()
	code := runMain(append(r.args("review.toml", "0123456"), "--pr", "3"), &out, &errs)
	if code != 2 || !strings.Contains(errs.String(), "--pr needs a [github] table") {
		t.Errorf("exit %d: %s", code, errs.String())
	}
}
