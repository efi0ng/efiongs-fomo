package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// With --model-key-secret the caller chooses the keys: a config that names another secret of this machine, for the model
// key and for the deploy key, gets neither, also when the flag is given empty. The decoy resolves by the config's own
// lookup, so reading the config's names would hand it on. With the flag the paid key is only the subscription's fallback: a
// config with no [model_login] is refused, whatever is granted, or its run would spend the key with the owner's switch off.
func TestAGrantedModelKeyLeavesTheConfigNoSecretToName(t *testing.T) {
	const decoy, granted = "sk-DECOY-another-secret-of-this-machine", "sk-GRANTED-0004"
	r := newRefusalRig(t)
	root := filepath.Dir(r.work)
	keyFile := filepath.Join(root, "deploy.key")
	for path, text := range map[string]string{
		filepath.Join(root, "secrets.env"): "TEST_OTHER_SECRET=" + decoy + "\nTEST_GRANTED=" + granted + "\n",
		keyFile:                            "deploy-from-file\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{ModelKeyEnv: "TEST_OTHER_SECRET", DeployKeyEnv: "TEST_OTHER_SECRET", Git: config.Git{RepoURL: "git@example.com:o/r.git"}}
	cfg.ModelLogin.Subject = "models.login"
	for _, c := range []struct{ name, flag, keyFile, model, deploy, refusal string }{
		{"granted", "TEST_GRANTED", keyFile, granted, "deploy-from-file\n", ""},
		{"given empty", "", keyFile, "", "deploy-from-file\n", ""},
		{"a granted name that is not held refuses no subscription run", "TEST_NOT_HELD", keyFile, "", "deploy-from-file\n", ""},
		{"granted, no deploy key file", "TEST_GRANTED", "", "", "", "--deploy-key-file"},
		{"given empty, no deploy key file", "", "", "", "", "--deploy-key-file"},
		{"granted and held, no [model_login]", "TEST_GRANTED", keyFile, "", "", "[model_login]"},
		{"given empty, no [model_login]", "", keyFile, "", "", "[model_login]"},
	} {
		asked := cfg
		if c.refusal == "[model_login]" {
			asked.ModelLogin = config.ModelLogin{}
		}
		model, deploy, err := request{settingsFrom: r.work, modelKeySecret: &c.flag, deployKeyFile: c.keyFile}.keys(asked)
		if model != c.model || deploy != c.deploy {
			t.Errorf("%s: the job would hold model key %q and deploy key %q", c.name, model, deploy)
		}
		if c.refusal == "" && err != nil || c.refusal != "" && (err == nil || !strings.Contains(err.Error(), c.refusal) || strings.Contains(err.Error(), "TEST_OTHER_SECRET")) {
			t.Errorf("%s: %v", c.name, err)
		}
	}

	// on the command line, an empty value is the flag given: the config's own key, which the machine holds, is not read
	if err := os.WriteFile(filepath.Join(root, "secrets.env"), []byte("TEST_MODEL_KEY="+decoy+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.login, "agent.json"), []byte(`{"user":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := runMain(append(r.args("review.toml", "0123456"), "--model-key-secret", ""), &out, &errs)
	if code != 3 || !strings.Contains(errs.String(), "[model_login]") || strings.Contains(errs.String(), "TEST_MODEL_KEY") {
		t.Errorf("an empty --model-key-secret: exit %d: %s", code, errs.String())
	}
}
