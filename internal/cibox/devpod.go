package cibox

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

// DevPod is the box file's part of the machine file the Factory's `dev-pod` reads on this computer. Every path is below this user's local folder; the file holds names
// of files and keys, never a value.
type DevPod struct {
	// Files name the local files a pod's secret files read (keys of the machine file's [files]); the GitHub App's key file, named by the computer's own setting, is also there as app_key.
	Files map[string]string `toml:"files" optional:"true"`
	// AppKeyFrom and AppKeySetting say whose GitHub App key file dev pods get: the file of Files with that name (the dev bot's own secrets) holds a setting with
	// that name, whose value is the key file's path. Without them, the computer's own App key file (the landing bot's) is named.
	AppKeyFrom    string `toml:"app_key_from" optional:"true"`
	AppKeySetting string `toml:"app_key_setting" optional:"true"`
	// PaidKey is the name of the paid model key in the file of Files named by PaidKeyFile.
	PaidKey     string `toml:"paid_key" optional:"true"`
	PaidKeyFile string `toml:"paid_key_file" optional:"true"`
	// Model is the OpenAI model the one tiny check question goes to before a pod is rented; ClaudeTokenFile and ClaudeTokenField say where Claude's token is.
	// A model without a file is the Factory's own login file, DefaultClaudeTokenFile in the base's logins folder.
	Model            string `toml:"model" optional:"true"`
	ClaudeTokenFile  string `toml:"claude_token_file" optional:"true"`
	ClaudeTokenField string `toml:"claude_token_field" optional:"true"`
	// Targets are the machine file's own [[targets]] entries: an account's facts and the Factory's logins for it. What a `dev-pod` would refuse, `ci-box
	// dev-pod-settings` refuses with the loader's own check, so a fault in one stops no other command.
	Targets []config.Target `toml:"targets" optional:"true"`
	// ExtraFile is a file of more tables that other tooling keeps up to date, added to the machine file when it is there: full [[targets]] entries, and
	// entries of a box file entry's name that only add secret_files to it. It holds tables only: no key of the machine file's own.
	ExtraFile string `toml:"extra_file" optional:"true"`
}

func (p *DevPod) validate() error {
	if p == nil {
		return nil
	}
	local := map[string]string{"dev_pod.extra_file": p.ExtraFile, "dev_pod.claude_token_file": p.ClaudeTokenFile}
	for name, f := range p.Files {
		if name == AppKeyEntry {
			return fmt.Errorf("dev_pod.files.%s is the GitHub App's key file, which the computer's own setting names", AppKeyEntry)
		}
		local["dev_pod.files."+name] = f
	}
	for key, f := range local {
		if f != "" && !filepath.IsLocal(filepath.FromSlash(f)) {
			return fmt.Errorf("%s %q must be a path inside the user's local folder", key, f)
		}
	}
	if (p.AppKeyFrom == "") != (p.AppKeySetting == "") {
		return errors.New("dev_pod.app_key_from and dev_pod.app_key_setting go together")
	}
	if _, ok := p.Files[p.AppKeyFrom]; p.AppKeyFrom != "" && !ok {
		return fmt.Errorf("dev_pod.app_key_from %q is not a name in dev_pod.files", p.AppKeyFrom)
	}
	if (p.PaidKey == "") != (p.PaidKeyFile == "") {
		return errors.New("dev_pod.paid_key and dev_pod.paid_key_file go together")
	}
	if _, ok := p.Files[p.PaidKeyFile]; p.PaidKeyFile != "" && !ok {
		return fmt.Errorf("dev_pod.paid_key_file %q is not a name in dev_pod.files", p.PaidKeyFile)
	}
	if (p.ClaudeTokenFile != "" || p.ClaudeTokenField != "") && p.Model == "" {
		return errors.New("dev_pod.model is needed with the Claude token's file")
	}
	return nil
}
