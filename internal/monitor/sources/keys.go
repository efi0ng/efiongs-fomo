package sources

import (
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// The secrets the readings from outside ask for, by their names in the computer's secrets files (the files the settings list). The names
// are the ones the Factory's own tools use for the GitHub App and DigitalOcean; the providers' are the account keys.
const (
	keyGitHubClient  = "GITHUB_AGENT_CLIENT_ID"
	keyGitHubKeyFile = "GITHUB_AGENT_APP_KEY_FILE"
	keyGitHubOwner   = "GITHUB_OWNER_LOGIN"
	keyDigitalOcean  = "DIGITAL_OCEAN_ADMIN_API_KEY"
	keyVastAI        = "VASTAI_ADMIN_API_KEY"
)

// keyRunPod are the names of the RunPod account's keys: one account may have several.
var keyRunPod = []string{"RUNPOD_KEY", "RUNPOD_CI_KEY"}

// Secrets are the computer's secrets, read afresh at each use so a key written later is seen. A missing file adds nothing; a file that cannot
// be understood is an error naming the file and the line, never a value.
type Secrets func() (map[string]string, error)

// SecretsFrom reads the files in order, a later one winning.
func SecretsFrom(files []string) Secrets {
	return func() (map[string]string, error) { return secretfile.Load(files) }
}

// Get is the value of a secret, empty when it is not set.
func (s Secrets) Get(name string) (string, error) {
	values, err := s()
	if err != nil {
		return "", unavailableBecause(err.Error(), "the secrets files can't be read")
	}
	return values[name], nil
}

// Require is the value of a secret, or a reading that cannot tell and names the secret.
func (s Secrets) Require(name string) (string, error) {
	v, err := s.Get(name)
	if err == nil && v == "" {
		return "", unavailable("%s is not set", name)
	}
	return v, err
}
