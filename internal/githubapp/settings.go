package githubapp

import (
	"fmt"
	"os"
	"path/filepath"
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

// LoadSettings reads, by path and at each call, the App's GITHUB_AGENT_CLIENT_ID and GITHUB_AGENT_APP_KEY_FILE from
// the files SECRETS_FILES names and the owner's GITHUB_OWNER_LOGIN from the file SETTINGS_FILE names. The pointers
// come from the process environment, else from the .env of checkout (the one that supplies the App). A key set in
// the environment wins. A missing key is refused by its name, never with a value.
func LoadSettings(checkout string, environ []string, home string) (Settings, error) {
	own := map[string]string{}
	if data, err := os.ReadFile(filepath.Join(checkout, ".env")); err == nil {
		values, perr := secretfile.Parse(string(data), filepath.Join(checkout, ".env"))
		if perr != nil {
			return Settings{}, perr
		}
		own = values
	}
	env := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			env[k] = v
		}
	}
	pointer := func(name string) string {
		if v, ok := env[name]; ok {
			return v
		}
		return own[name]
	}
	var files []string
	if p := secretfile.Paths(pointer("SETTINGS_FILE"), environ, home); len(p) > 0 {
		files = append(files, p[0])
	}
	files = append(files, secretfile.Paths(pointer("SECRETS_FILES"), environ, home)...)
	merged, err := secretfile.Load(files)
	if err != nil {
		return Settings{}, err
	}
	get := func(name string) string {
		if v := env[name]; v != "" {
			return v
		}
		if v := merged[name]; v != "" {
			return v
		}
		return own[name]
	}
	s := Settings{ClientID: get("GITHUB_AGENT_CLIENT_ID"), KeyFile: get("GITHUB_AGENT_APP_KEY_FILE"), OwnerLogin: get("GITHUB_OWNER_LOGIN")}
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
