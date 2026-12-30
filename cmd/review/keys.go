package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// noModelKey is what a message calls the paid key when --model-key-secret is given empty.
const noModelKey = "no model key granted"

// keys reads the model key, and the deploy key of an ssh repo_url, from the environment, else from the secrets files
// of the settings checkout's .env; the deploy key then from --deploy-key-file. With --model-key-secret the caller chooses
// instead of the config (grantedKeys). A refusal names a variable, never a value.
func (q request) keys(cfg config.Config) (modelKey, deployKey string, err error) {
	if q.modelKeySecret != nil {
		return q.grantedKeys(cfg)
	}
	lookup, from, err := q.lookup()
	if err != nil {
		return "", "", err
	}
	if modelKey = lookup(cfg.ModelKeyEnv); modelKey == "" && !cfg.ModelLogin.Set() { // a subscription run needs no paid key
		return "", "", fmt.Errorf("%s (the model key) is set neither in the environment nor in the secrets files of %s", cfg.ModelKeyEnv, from)
	}
	if !cfg.NeedsDeployKey() {
		return modelKey, "", nil
	}
	if deployKey = lookup(cfg.DeployKeyEnv); deployKey == "" && q.deployKeyFile != "" {
		if deployKey, err = readDeployKey(q.deployKeyFile); err != nil {
			return "", "", err
		}
	}
	if strings.TrimSpace(deployKey) == "" {
		return "", "", fmt.Errorf("%s (the deploy key) is set neither in the environment, the secrets files of %s nor --deploy-key-file", cfg.DeployKeyEnv, from)
	}
	return modelKey, deployKey, nil
}

// grantedKeys is for a caller that reviews other people's configs with its own secrets (`review answer`): a config that
// could name the keys would send any secret of this machine to a pod that runs the repository's commands. Its paid key is
// only the subscription's fallback: with no [model_login] the run would spend it whatever the owner's paid-key switch says.
// That is judged here, on the config the run uses: the decoder ignores a key's case, so another reading of the same file may
// differ.
func (q request) grantedKeys(cfg config.Config) (modelKey, deployKey string, err error) {
	if !cfg.ModelLogin.Set() {
		return "", "", errors.New("[model_login] is not set: with --model-key-secret the paid key is only the subscription's fallback")
	}
	if name := *q.modelKeySecret; name != "" {
		lookup, _, err := q.lookup()
		if err != nil {
			return "", "", err
		}
		modelKey = lookup(name)
	}
	if !cfg.NeedsDeployKey() {
		return modelKey, "", nil
	}
	if q.deployKeyFile != "" {
		if deployKey, err = readDeployKey(q.deployKeyFile); err != nil {
			return "", "", err
		}
	}
	if strings.TrimSpace(deployKey) == "" {
		return "", "", errors.New("--deploy-key-file gives no deploy key")
	}
	return modelKey, deployKey, nil
}

// modelKeyName is what a message calls the paid key in place of the config's variable; "" when the config names it.
func (q request) modelKeyName() string {
	if q.modelKeySecret == nil {
		return ""
	}
	return cmp.Or(*q.modelKeySecret, noModelKey)
}

// lookup finds a key by name for the settings checkout, which it also names.
func (q request) lookup() (func(string) string, string, error) {
	from := cmp.Or(q.settingsFrom, ".")
	home, _ := os.UserHomeDir()
	lookup, err := secretfile.Lookup(from, os.Environ(), home)
	return lookup, from, err
}

func readDeployKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("the deploy key file cannot be read: %w", err)
	}
	return string(data), nil
}
