package secretfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// The keys that say where the files are and who is asking.
const (
	SecretsPointer  = "SECRETS_FILES"
	SettingsPointer = "SETTINGS_FILE"
	IdentityKey     = "FOMO_IDENTITY"
)

// Source says where a lookup reads: the process environment, the user's home, and the checkout whose .env is a layer.
type Source struct {
	Checkout        string   // the folder whose .env is read; "" is the current folder
	Environ         []string // KEY=VALUE, as os.Environ
	Home            string
	GOOS            string   // "" is this system
	DefaultSettings string   // the settings file a project's own default names, read when SETTINGS_FILE is not set
	Given           []string // pointers given on a command line: they replace SECRETS_FILES, never the base's files
}

// Values are the keys one lookup found. A value is never printed by anything here.
type Values struct {
	values  map[string]string
	secrets []string
}

// Get is the value of name, "" when it is nowhere.
func (v *Values) Get(name string) string { return v.values[name] }

// SecretsFiles are the project's secrets files, for a program that reads them itself.
func (v *Values) SecretsFiles() []string { return v.secrets }

// Resolve reads, now, every layer; a later one wins, and an empty value is unset and replaces nothing:
//  1. the base's secrets folder: settings.env, secrets.env, secrets.<FOMO_IDENTITY>.env;
//  2. the checkout's .env;
//  3. the project's files: every SETTINGS_FILE path (else DefaultSettings), then SECRETS_FILES (else Given);
//  4. the process environment.
//
// The pointers and FOMO_IDENTITY come from the environment, else the .env. A file that is not there adds nothing; a
// refusal names a file and a line, never a value.
func Resolve(src Source) (*Values, error) {
	goos := src.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	env := map[string]string{}
	for _, kv := range src.Environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" && v != "" {
			env[fold(goos, k)] = v
		}
	}
	own, err := loadFile(filepath.Join(src.Checkout, ".env"))
	if err != nil {
		return nil, err
	}
	pick := func(name string) string {
		if v := env[fold(goos, name)]; v != "" {
			return v
		}
		return own[name]
	}

	identity := pick(IdentityKey)
	if strings.ContainsAny(identity, `/\`) || identity == "." || identity == ".." {
		return nil, fmt.Errorf("%s is a name, not a path (the value is not shown)", IdentityKey)
	}
	system := machinedir.System{GOOS: goos, Home: func() (string, error) { return src.Home, nil },
		Getenv: func(name string) string { return env[fold(goos, name)] }}
	files := BaseFiles(system, identity)

	merged := map[string]string{}
	overlay := func(path string) error {
		values, err := loadFile(path)
		for k, v := range values {
			if v != "" {
				merged[k] = v
			}
		}
		return err
	}
	for _, file := range files {
		if err := overlay(file); err != nil {
			return nil, err
		}
	}
	for k, v := range own {
		if v != "" {
			merged[k] = v
		}
	}

	var project, secrets []string
	if p := pick(SettingsPointer); p != "" {
		project = Paths(p, src.Environ, src.Home)
	} else if src.DefaultSettings != "" {
		project = []string{src.DefaultSettings}
	}
	if len(src.Given) > 0 {
		for _, g := range src.Given {
			secrets = append(secrets, Paths(g, src.Environ, src.Home)...)
		}
	} else {
		secrets = Paths(pick(SecretsPointer), src.Environ, src.Home)
	}
	for _, file := range append(project, secrets...) {
		if err := overlay(file); err != nil {
			return nil, err
		}
	}
	for _, kv := range src.Environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" && v != "" {
			merged[k] = v
		}
	}
	return &Values{values: merged, secrets: secrets}, nil
}

// BaseFiles are the Factory's own settings and secrets files in the base's secrets folder, in the order Resolve reads
// them: settings.env, secrets.env and, with an identity, secrets.<identity>.env. None when the machine has no base folder.
func BaseFiles(system machinedir.System, identity string) []string {
	dir, err := system.Secrets()
	if err != nil {
		return nil
	}
	files := []string{filepath.Join(dir, "settings.env"), filepath.Join(dir, "secrets.env")}
	if identity != "" {
		files = append(files, filepath.Join(dir, "secrets."+identity+".env"))
	}
	return files
}

// Lookup is Resolve for a checkout with no project default and no given files: the function gives "" for a name that
// is nowhere.
func Lookup(checkout string, environ []string, home string) (func(name string) string, error) {
	v, err := Resolve(Source{Checkout: checkout, Environ: environ, Home: home})
	if err != nil {
		return nil, err
	}
	return v.Get, nil
}

// fold makes a name comparable: Windows names are not case-sensitive.
func fold(goos, name string) string {
	if goos == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// loadFile is one file's pairs; none when it is not there.
func loadFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, errors.Unwrap(err))
	}
	return Parse(string(data), path)
}
