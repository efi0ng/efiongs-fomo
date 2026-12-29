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

// NotSetError is LoadSettings finding no App set up: these names are in no layer of the lookup.
type NotSetError struct{ Names []string }

func (e *NotSetError) Error() string {
	return "not set in the environment, .env or the files it names: " + strings.Join(e.Names, ", ")
}

// LoadSettings reads, by path and at each call, the App's GITHUB_AGENT_CLIENT_ID, GITHUB_AGENT_APP_KEY_FILE and
// GITHUB_OWNER_LOGIN through the one lookup (secretfile.Resolve) for checkout (the one that supplies the App). A missing
// key is refused by its name, never with a value (*NotSetError). Where the identity's own files name a client id, the one
// found must be it: a later layer's App would act as someone else.
func LoadSettings(checkout string, environ []string, home string) (Settings, error) {
	v, err := secretfile.Resolve(secretfile.Source{Checkout: checkout, Environ: environ, Home: home})
	if err != nil {
		return Settings{}, err
	}
	s := Settings{ClientID: v.Get("GITHUB_AGENT_CLIENT_ID"), KeyFile: v.Get("GITHUB_AGENT_APP_KEY_FILE"), OwnerLogin: v.Get("GITHUB_OWNER_LOGIN")}
	if own := v.Own("GITHUB_AGENT_CLIENT_ID"); own != "" && own != s.ClientID {
		return Settings{}, fmt.Errorf("GITHUB_AGENT_CLIENT_ID is not the one identity %s's own files (secrets.%[1]s.env, settings.%[1]s.env) name: "+
			"the environment, .env or a project file sets another (values not shown)", v.Identity())
	}
	var missing []string
	for _, k := range []struct{ name, value string }{
		{"GITHUB_AGENT_CLIENT_ID", s.ClientID}, {"GITHUB_AGENT_APP_KEY_FILE", s.KeyFile}, {"GITHUB_OWNER_LOGIN", s.OwnerLogin},
	} {
		if k.value == "" {
			missing = append(missing, k.name)
		}
	}
	if len(missing) > 0 {
		return Settings{}, &NotSetError{Names: missing}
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
