package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

// `review answer` needs a daemon file with a [reviews] table: anything else is a usage error, before anything is read or
// asked of GitHub.
func TestAnswerNeedsADaemonFileWithAReviewsTable(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "d.toml")
	text := "dir = \"/srv/d\"\n[jobs]\nrunner = \"/bin/r\"\nconfig = \"/etc/r.toml\"\ncredentials = \"/etc/c.json\"\n[[project]]\nrepo = \"acme/widgets\"\ncheckout = \"/srv/c\"\ndir = \"/srv/j\"\nwork = \"/srv/w\"\njob_kind = \"w-test\"\nlog_prefix = \"w\"\nclient_id = \"Iv1.x\"\nkey_file = \"/etc/k.pem\"\nbox = \"example-product\"\n[logstore]\nprogram = \"/p\"\nconfig = \"/c\"\n"
	if err := os.WriteFile(plain, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"no file":       {"answer"},
		"missing file":  {"answer", "--daemon-file", filepath.Join(t.TempDir(), "none.toml")},
		"no [reviews]":  {"answer", "--daemon-file", plain},
		"unknown flags": {"answer", "--daemon-file", plain, "--request", "1"},
	} {
		var out, errs bytes.Buffer
		if code := runMain(args, &out, &errs); code != run.ExitUsage {
			t.Errorf("%s: status %d (%s)", name, code, strings.TrimSpace(errs.String()))
		}
	}
}

// On a central Droplet the settings folder is the Factory's own: its .env names the box's secrets file, which holds the
// model key and the Linear login, and no key is handed to every review, so no product's key or .env is read.
func TestACentralDropletsReviewJobTakesItsOwnSecretsAndNoProductsKey(t *testing.T) {
	home, release := t.TempDir(), t.TempDir()
	secrets := filepath.Join(home, "secrets.env")
	daemonFile := filepath.Join(home, "factory.toml")
	for path, text := range map[string]string{
		secrets:                        "LINEAR_API_KEY=lin-central\nMODEL_KEY_X=model-central\n",
		filepath.Join(release, ".env"): "SECRETS_FILES=" + secrets + "\n",
		daemonFile: fmt.Sprintf("dir = %q\n[jobs]\nrunner = \"/bin/r\"\nconfig = \"/etc/r.toml\"\ncredentials = \"/etc/c.json\"\n[logstore]\nprogram = \"/bin/cistore\"\nconfig = \"/etc/s.toml\"\n"+
			"[reviews]\nkind = \"review\"\ndir = %q\nprogress = [\"/bin/progress\", \"link\"]\n[[reviews.repo]]\nname = \"acme/private\"\nconfig = \"review.toml\"\ntemplate = \"docs/p.md\"\n"+
			"client_id = \"Iv1.x\"\nkey_file = \"/etc/k.pem\"\nmodel_key_secret = \"MODEL_KEY_X\"\ndeploy_key_file = \"/srv/keys/private\"\nssh_command = \"ssh -i /srv/keys/private\"\n"+
			"[[project]]\nrepo = \"acme/widgets\"\ncheckout = \"/srv/c\"\ndir = \"/srv/j\"\nwork = \"/srv/w\"\njob_kind = \"w-test\"\nlog_prefix = \"w\"\nclient_id = \"Iv1.x\"\nkey_file = \"/etc/k.pem\"\nbox = \"example-product\"\n", home, home),
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": home, "XDG_CACHE_HOME": home, "LINEAR_API_URL": "",
		"LINEAR_API_KEY": "", "LINEAR_CLIENT_ID": "", "LINEAR_CLIENT_SECRET": "", "SECRETS_FILES": "", "SETTINGS_FILE": "", "FOMO_IDENTITY": "", "MODEL_KEY_X": ""} {
		t.Setenv(name, value)
	}
	var out, errs bytes.Buffer
	job, err := answerJob([]string{"--daemon-file", daemonFile, "--settings-from", release, "--pool-login", home}, &out, &errs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := job.Plans(); err != nil {
		t.Errorf("the Linear login of the box's secrets file: %v", err)
	}
	if job.Repos[0].ModelKeySecret != "MODEL_KEY_X" {
		t.Errorf("the repository's granted secret: %q", job.Repos[0].ModelKeySecret)
	}
	if keys := job.Keys(job.Repos[0].ModelKeySecret); !slices.Contains(keys, "model-central") {
		t.Errorf("the keys %d do not hold the box's model key", len(keys))
	}
	if keys := job.Keys(""); len(keys) != 0 {
		t.Errorf("no secret granted and no key for all, yet %d keys", len(keys))
	}
	forAll := filepath.Join(home, "for-all")
	if err := os.WriteFile(forAll, []byte("deploy-for-all"), 0o600); err != nil {
		t.Fatal(err)
	}
	given, err := answerJob([]string{"--daemon-file", daemonFile, "--settings-from", release, "--deploy-key-file", forAll}, &out, &errs)
	if err != nil {
		t.Fatal(err)
	}
	if keys := given.Keys("MODEL_KEY_X"); !slices.Equal(keys, []string{"model-central", "deploy-for-all"}) {
		t.Errorf("with a deploy key file for all, %d keys are scrubbed, not both", len(keys))
	}
	if slices.Contains(job.Pass, "--deploy-key-file") || job.Repos[0].DeployKeyFile != "/srv/keys/private" || job.Repos[0].SSHCommand == "" {
		t.Errorf("handed to every review %v; the repository %q %q", job.Pass, job.Repos[0].DeployKeyFile, job.Repos[0].SSHCommand)
	}
	// a relative [reviews] dir is made absolute: review run starts in the checkout, where it would name another folder
	central, err := os.ReadFile(daemonFile)
	if err != nil {
		t.Fatal(err)
	}
	relative := strings.Replace(string(central), fmt.Sprintf("kind = \"review\"\ndir = %q", home), "kind = \"review\"\ndir = \"reviews\"", 1)
	if err := os.WriteFile(daemonFile, []byte(relative), 0o600); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs("reviews")
	if err != nil {
		t.Fatal(err)
	}
	if moved, err := answerJob([]string{"--daemon-file", daemonFile, "--settings-from", release}, &out, &errs); err != nil || moved.Dir != want {
		t.Errorf("a relative [reviews] dir: %+v, %v", moved, err)
	}
	if err := os.WriteFile(secrets, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := job.Plans(); err == nil {
		t.Error("a Linear login was found that the box's secrets file does not hold")
	}
}

// review run starts in the review checkout, so the paths handed on must be absolute: a relative one would mean another place there.
func TestAnswerHandsOnAbsolutePathsAndAlwaysTheSettingsCheckout(t *testing.T) {
	from, err := absolute("", ".")
	if err != nil || !filepath.IsAbs(from) {
		t.Fatalf("the default settings checkout: %q, %v", from, err)
	}
	key, err := absolute(filepath.Join("keys", "deploy"), "")
	if err != nil || !filepath.IsAbs(key) {
		t.Fatalf("a relative deploy key file: %q, %v", key, err)
	}
	if got := passed(from, "", ""); len(got) != 2 || got[0] != "--settings-from" || got[1] != from {
		t.Errorf("only the settings checkout: %v", got)
	}
	if got := passed(from, "pool", key); len(got) != 6 {
		t.Errorf("all three: %v", got)
	}
	// The daemon's own Factory release (the settings checkout's placed package) goes on, so the pods this review rents take it.
	checkout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, ".fomo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".fomo", "placed.json"), []byte(`{"package":"v0.20261225.1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := passed(checkout, "", ""); len(got) != 4 || got[2] != "--host-package" || got[3] != "v0.20261225.1" {
		t.Errorf("the daemon's release: %v", got)
	}
}
