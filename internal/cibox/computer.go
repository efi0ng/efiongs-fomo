package cibox

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// The names of the two settings that point at the computer's files, which the box's own .env names too.
const (
	SecretsPointer  = secretfile.SecretsPointer
	SettingsPointer = secretfile.SettingsPointer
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
type Computer struct{ found *secretfile.Values }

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

// System is the Factory's machine folders on this computer, from the environment and home the commands were given.
func (w Where) System() machinedir.System {
	env := environ(w.Environ)
	return machinedir.System{GOOS: w.GOOS, Getenv: func(k string) string { return env[k] }, Home: func() (string, error) { return w.Home, nil }}
}

// Credentials is this computer's folder for the box's logins and keys: the Factory's `ci` folder, or this project's older folder below the local folder
// while that is there and the new one is not (nothing is moved, so no login lands outside the deny rules in force).
func (s Settings) Credentials(w Where) string {
	old := filepath.Join(w.Home, ".local", "share", s.PC.Folder)
	if local := LocalFolder(w); local != "" {
		old = filepath.Join(local, s.PC.Folder)
	}
	ci, err := w.System().CI()
	if err != nil {
		return old
	}
	return machinedir.Prefer(ci, old)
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

// Computer reads the computer's values through the one lookup (secretfile.Resolve): the Factory's files in the base's
// secrets folder, the project's .env, the project's files (SETTINGS_FILE, else the project's default settings file below
// the local folder, then SECRETS_FILES), then the process environment; a missing file adds nothing.
func (s Settings) Computer(w Where) (*Computer, error) {
	src := secretfile.Source{Checkout: w.Root, Environ: w.Environ, Home: w.Home, GOOS: w.GOOS}
	if local := LocalFolder(w); local != "" {
		src.DefaultSettings = filepath.Join(local, filepath.FromSlash(s.PC.SettingsFile))
	}
	v, err := secretfile.Resolve(src)
	if err != nil {
		return nil, err
	}
	return &Computer{found: v}, nil
}

// Get is the value of name, "" when there is none.
func (c *Computer) Get(name string) string { return c.found.Get(name) }

// SecretsFiles are the secrets files' paths, for a program that reads them itself so no value passes through here.
func (c *Computer) SecretsFiles() []string { return c.found.SecretsFiles() }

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
	if v := c.found.Get(name); v != "" {
		return v, nil
	}
	return "", fmt.Errorf("%s is not set in this computer's secrets", name)
}
