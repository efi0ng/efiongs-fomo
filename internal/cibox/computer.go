package cibox

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// The names of the two settings that point at the computer's files, which the box's own .env names too.
const (
	SecretsPointer  = "SECRETS_FILES"
	SettingsPointer = "SETTINGS_FILE"
)

// Where says which computer this is: the process environment, the user's home and platform, and the project's folder.
type Where struct {
	Root    string   // the project's folder: its .env names the files
	Environ []string // KEY=VALUE, as os.Environ
	Home    string
	GOOS    string
}

// Computer is this computer's secrets and settings, by name. A value is never printed by anything here; a refusal names
// a file and a line.
type Computer struct {
	values  map[string]string
	secrets []string
}

// LocalFolder is the folder this user's tools keep their files in: %LOCALAPPDATA% on Windows, Application Support on a
// Mac, the config folder elsewhere. "" when the environment does not say.
func LocalFolder(w Where) string {
	env := environ(w.Environ)
	switch {
	case w.GOOS == "windows":
		return env["LOCALAPPDATA"]
	case w.Home == "":
		return ""
	case w.GOOS == "darwin":
		return filepath.Join(w.Home, "Library", "Application Support")
	case filepath.IsAbs(env["XDG_CONFIG_HOME"]):
		return env["XDG_CONFIG_HOME"]
	}
	return filepath.Join(w.Home, ".config")
}

// Credentials is this computer's folder for the box's logins and keys.
func (s Settings) Credentials(w Where) string {
	if local := LocalFolder(w); local != "" {
		return filepath.Join(local, s.PC.Folder)
	}
	return filepath.Join(w.Home, ".local", "share", s.PC.Folder)
}

// CredentialsFor is the folder of the box named name: the live box's own folder, and a folder of its own for each trial
// box, so a trial never touches the live box's logins.
func (s Settings) CredentialsFor(w Where, name string) string {
	if name == s.Droplet.Name {
		return s.Credentials(w)
	}
	return filepath.Join(s.Credentials(w), "trials", name)
}

// DeployKeyFile is this computer's copy of the project's read-only deploy key, a path below the user's home.
func (s Settings) DeployKeyFile(w Where) string {
	return filepath.Join(w.Home, filepath.FromSlash(s.PC.DeployKeyFile))
}

// Load reads the computer's values. The files are the ones the process environment names, else the project's `.env`:
// SECRETS_FILES (in order, a later file winning) and SETTINGS_FILE (the first), else the project's default settings
// file below the local folder. The process environment wins over every file; a missing file adds nothing.
func (s Settings) Computer(w Where) (*Computer, error) {
	env := environ(w.Environ)
	own, err := secretfile.Load([]string{filepath.Join(w.Root, ".env")})
	if err != nil {
		return nil, err
	}
	pointer := func(name string) (string, bool) {
		if v, ok := env[name]; ok {
			return v, true
		}
		v, ok := own[name]
		return v, ok
	}
	var layers []string
	if p, ok := pointer(SettingsPointer); ok {
		if paths := secretfile.Paths(p, w.Environ, w.Home); len(paths) > 0 {
			layers = append(layers, paths[0])
		}
	} else if local := LocalFolder(w); local != "" {
		layers = append(layers, filepath.Join(local, filepath.FromSlash(s.PC.SettingsFile)))
	}
	var secrets []string
	if p, ok := pointer(SecretsPointer); ok {
		secrets = secretfile.Paths(p, w.Environ, w.Home)
	}
	merged, err := secretfile.Load(append(layers, secrets...))
	if err != nil {
		return nil, err
	}
	for k, v := range env {
		if v != "" {
			merged[k] = v
		}
	}
	return &Computer{values: merged, secrets: secrets}, nil
}

// Get is the value of name, "" when there is none.
func (c *Computer) Get(name string) string { return c.values[name] }

// SecretsFiles are the secrets files' paths, for a program that reads them itself so no value passes through here.
func (c *Computer) SecretsFiles() []string { return c.secrets }

func environ(list []string) map[string]string {
	out := map[string]string{}
	for _, kv := range list {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			out[k] = v
		}
	}
	return out
}

// The computer's own secrets, which are the commands' and never the box's: names only, no value.
const (
	DigitalOceanKey    = "DIGITAL_OCEAN_ADMIN_API_KEY"
	TailscaleClientID  = "TS_OAUTH_CLIENT_ID"
	TailscaleClientKey = "TS_OAUTH_CLIENT_SECRET"
)

// Require is the value of name, or a refusal that names it.
func (c *Computer) Require(name string) (string, error) {
	if v := c.values[name]; v != "" {
		return v, nil
	}
	return "", fmt.Errorf("%s is not set in this computer's secrets", name)
}
