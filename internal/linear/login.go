package linear

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// Env is the process environment and the folder `.env` is read from. Tests build their own.
type Env struct {
	vars map[string]string
	list []string
	home string
	dir  string
}

// NewEnv wraps KEY=VALUE pairs (os.Environ's form); dir is where `.env` is read ("" is the current folder).
func NewEnv(pairs []string, home, dir string) *Env {
	e := &Env{vars: map[string]string{}, list: pairs, home: home, dir: dir}
	for _, kv := range pairs {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			e.vars[e.fold(k)] = v
		}
	}
	return e
}

// OSEnv is the running process's environment, with `.env` in the current folder.
func OSEnv() *Env {
	home, _ := os.UserHomeDir()
	return NewEnv(os.Environ(), home, "")
}

// fold makes a name comparable: Windows names are not case-sensitive.
func (e *Env) fold(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// Lookup is the environment's value and whether the variable is set at all.
func (e *Env) Lookup(name string) (string, bool) {
	v, ok := e.vars[e.fold(name)]
	return v, ok
}

// Get is the environment's value, "" when unset.
func (e *Env) Get(name string) string {
	v, _ := e.Lookup(name)
	return v
}

// FindSetting is the value of name through the one lookup (secretfile.Resolve): the environment, else the project's
// files, else .env, else the Factory's files. An empty value is the same as none. "" when none.
func (e *Env) FindSetting(name string) (string, error) {
	v, err := secretfile.Resolve(secretfile.Source{Checkout: e.dir, Environ: e.list, Home: e.home})
	if err != nil {
		return "", err
	}
	return v.Get(name), nil
}

const missingSource = "(environment, the files SECRETS_FILES or SETTINGS_FILE names, .env in the current directory, or the Factory's secrets folder)"

// FindLogin is the app login when LINEAR_CLIENT_ID and LINEAR_CLIENT_SECRET are both set, else the personal key.
func (e *Env) FindLogin() (Login, error) {
	id, err := e.FindSetting("LINEAR_CLIENT_ID")
	if err != nil {
		return nil, err
	}
	secret, err := e.FindSetting("LINEAR_CLIENT_SECRET")
	if err != nil {
		return nil, err
	}
	if id != "" && secret != "" {
		return NewAppLogin(id, secret, e.CacheDir()), nil
	}
	key, err := e.FindSetting("LINEAR_API_KEY")
	if err != nil {
		return nil, err
	}
	if key == "" {
		return nil, errors.New("LINEAR_API_KEY is not set " + missingSource)
	}
	return PersonalKey(key), nil
}

// CacheDir is the token's folder, `state/linear` in the Factory's machine folder, outside any repository; the older folder
// is used while it exists and the new one does not.
func (e *Env) CacheDir() string {
	home := e.Get("HOME")
	if home == "" {
		home = e.home
	}
	sys := machinedir.System{GOOS: runtime.GOOS, Getenv: e.Get, Home: func() (string, error) { return home, nil }}
	dir, err := sys.State("linear")
	if err != nil {
		return e.oldCacheDir()
	}
	return machinedir.Prefer(dir, e.oldCacheDir())
}

// oldCacheDir is where the token was kept before the Factory had one machine folder: LOCALAPPDATA first on every system,
// then XDG_CACHE_HOME, then ~/.cache.
func (e *Env) oldCacheDir() string {
	base := e.Get("LOCALAPPDATA")
	if base == "" {
		base = e.Get("XDG_CACHE_HOME")
	}
	if base == "" {
		home := e.Get("HOME")
		if home == "" {
			home = e.home
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "efiongs-fomo-linear")
}
