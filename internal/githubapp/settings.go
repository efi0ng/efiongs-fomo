package githubapp

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// Settings name the App and the owner. They hold paths and public identifiers; the key file's contents are read at
// each signing and never kept.
type Settings struct {
	ClientID   string
	KeyFile    string
	OwnerLogin string
}

// LoadSettings reads, by path and at each call, the App's GITHUB_AGENT_CLIENT_ID, GITHUB_AGENT_APP_KEY_FILE and
// GITHUB_OWNER_LOGIN through the one lookup (secretfile.Resolve) for checkout (the one that supplies the App). A missing
// key is refused by its name, never with a value.
func LoadSettings(checkout string, environ []string, home string) (Settings, error) {
	v, err := secretfile.Resolve(secretfile.Source{Checkout: checkout, Environ: environ, Home: home})
	if err != nil {
		return Settings{}, err
	}
	s := Settings{ClientID: v.Get("GITHUB_AGENT_CLIENT_ID"), KeyFile: v.Get("GITHUB_AGENT_APP_KEY_FILE"), OwnerLogin: v.Get("GITHUB_OWNER_LOGIN")}
	var missing []string
	for _, k := range []struct{ name, value string }{
		{"GITHUB_AGENT_CLIENT_ID", s.ClientID}, {"GITHUB_AGENT_APP_KEY_FILE", s.KeyFile}, {"GITHUB_OWNER_LOGIN", s.OwnerLogin},
	} {
		if k.value == "" {
			missing = append(missing, k.name)
		}
	}
	if len(missing) > 0 {
		return Settings{}, fmt.Errorf("not set in the environment, .env or the files it names: %s", strings.Join(missing, ", "))
	}
	return s, nil
}

var remotePattern = regexp.MustCompile(`^(?:https://(?:[^/@]+@)?github\.com/|ssh://git@github\.com/|git@github\.com:)([\w.-]+/[\w.-]+?)(?:\.git)?/?$`)

// RepoFromRemote is "owner/name" of a github.com remote url (https, scp-style or ssh).
func RepoFromRemote(url string) (string, error) {
	if m := remotePattern.FindStringSubmatch(strings.TrimSpace(url)); m != nil {
		return m[1], nil
	}
	return "", fmt.Errorf("origin is not a github.com repository url")
}
