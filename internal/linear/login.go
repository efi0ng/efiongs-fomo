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

const (
	secretsPointer  = "SECRETS_FILES"
	settingsPointer = "SETTINGS_FILE"
	envFile         = ".env"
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

func (e *Env) dotEnv() string { return filepath.Join(e.dir, envFile) }

// readEnvFile returns a file's pairs; none when it cannot be read. A line outside the subset is refused by its
// number, never its text (a line may be a secret).
func readEnvFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]string{}, nil
	}
	return secretfile.Parse(string(data), path)
}

// namedFiles are the files the key `pointer` names: from the environment, else from `.env`. Later wins.
func (e *Env) namedFiles(pointer string) ([]string, error) {
	value, ok := e.Lookup(pointer)
	if !ok {
		pairs, err := readEnvFile(e.dotEnv())
		if err != nil {
			return nil, err
		}
		value = pairs[pointer]
	}
	return secretfile.Paths(value, e.list, e.home), nil
}

// FindSetting is the environment's value of name, else the last SECRETS_FILES file that holds it, else the
// SETTINGS_FILE's, else `.env`'s. An empty value is the same as none and falls through. "" when none.
func (e *Env) FindSetting(name string) (string, error) {
	if v := e.Get(name); v != "" {
		return v, nil
	}
	var files []string
	for _, pointer := range []string{secretsPointer, settingsPointer} {
		named, err := e.namedFiles(pointer)
		if err != nil {
			return "", err
		}
		for i := len(named) - 1; i >= 0; i-- {
			files = append(files, named[i])
		}
	}
	files = append(files, e.dotEnv())
	for _, path := range files {
		pairs, err := readEnvFile(path)
		if err != nil {
			return "", err
		}
		if v := pairs[name]; v != "" {
			return v, nil
		}
	}
	return "", nil
}

const missingSource = "(environment, the files SECRETS_FILES names, the file SETTINGS_FILE names, or .env in the current directory)"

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
