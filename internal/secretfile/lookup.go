package secretfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	goos     string
	values   map[string]string // by name as machinedir.Fold has it
	identity string
	own      map[string]string // what the identity's own files hold, by the same names
	secrets  []string
}

// Get is the value of name, "" when it is nowhere. On Windows the name matches in any case.
func (v *Values) Get(name string) string { return v.values[machinedir.Fold(v.goos, name)] }

// Identity is who the lookup was made for: FOMO_IDENTITY from the environment, else the checkout's .env; "" is none.
func (v *Values) Identity() string { return v.identity }

// Own is the value of name in the identity's own files, whatever a later layer says; "" when they do not name it or there
// is no identity.
func (v *Values) Own(name string) string { return v.own[machinedir.Fold(v.goos, name)] }

// SecretsFiles are the project's secrets files, for a program that reads them itself.
func (v *Values) SecretsFiles() []string { return v.secrets }

// Resolve reads, now, every layer; a later one wins, and an empty value is unset and replaces nothing:
//  1. the base's secrets folder: settings.env, secrets.env, secrets.<FOMO_IDENTITY>.env, settings.<FOMO_IDENTITY>.env;
//  2. the checkout's .env;
//  3. the project's files: every SETTINGS_FILE path (else DefaultSettings), then SECRETS_FILES (else Given);
//  4. the process environment.
//
// The pointers and FOMO_IDENTITY come from the environment, else the .env; a relative path the .env names is taken from the
// checkout's folder, one the environment names from the current folder. A file that is not there adds nothing; a
// refusal names a file and a line, never a value.
func Resolve(src Source) (*Values, error) {
	goos := src.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	getenv := machinedir.Lookup(goos, src.Environ)
	// Every file's names are folded as they are read: two spellings of one name must not be left to map order.
	fold := func(name string) string { return machinedir.Fold(goos, name) }
	dotEnv, err := loadFile(filepath.Join(src.Checkout, ".env"), fold)
	if err != nil {
		return nil, err
	}
	pick := func(name string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return dotEnv[fold(name)]
	}

	// pointed is the files a pointer names, wherever the pointer came from.
	pointed := func(name string) []string {
		paths := Paths(pick(name), src.Environ, src.Home)
		if getenv(name) == "" {
			for i, path := range paths {
				if relative(path) {
					paths[i] = filepath.Join(src.Checkout, path)
				}
			}
		}
		return paths
	}

	system := machinedir.System{GOOS: goos, Home: func() (string, error) { return src.Home, nil }, Getenv: getenv}
	identity := pick(IdentityKey)
	shared, identityFiles, err := baseFiles(system, identity)
	if err != nil {
		return nil, err
	}

	merged, own := map[string]string{}, map[string]string{}
	put := func(into map[string]string, k, v string) {
		if v != "" {
			into[machinedir.Fold(goos, k)] = v
		}
	}
	set := func(k, v string) { put(merged, k, v) }
	overlay := func(path string) error {
		values, err := loadFile(path, fold)
		for k, v := range values {
			set(k, v)
		}
		return err
	}
	for _, file := range shared {
		if err := overlay(file); err != nil {
			return nil, err
		}
	}
	for _, file := range identityFiles {
		values, err := loadFile(file, fold)
		if err != nil {
			return nil, err
		}
		for k, v := range values {
			set(k, v)
			put(own, k, v)
		}
	}
	for k, v := range dotEnv {
		set(k, v)
	}

	var project, secrets []string
	if pick(SettingsPointer) != "" {
		project = pointed(SettingsPointer)
	} else if src.DefaultSettings != "" {
		project = []string{src.DefaultSettings}
	}
	if len(src.Given) > 0 {
		for _, g := range src.Given {
			secrets = append(secrets, Paths(g, src.Environ, src.Home)...)
		}
	} else {
		secrets = pointed(SecretsPointer)
	}
	for _, file := range append(project, secrets...) {
		if err := overlay(file); err != nil {
			return nil, err
		}
	}
	for _, kv := range src.Environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			set(k, v)
		}
	}
	return &Values{goos: goos, values: merged, identity: identity, own: own, secrets: secrets}, nil
}

// relative is whether path depends on the folder it is read from: a rooted path and one on a drive do not.
func relative(path string) bool {
	return !filepath.IsAbs(path) && filepath.VolumeName(path) == "" && !os.IsPathSeparator(path[0])
}

// CheckIdentity refuses an identity that is a path; the value is not shown.
func CheckIdentity(identity string) error {
	if strings.ContainsAny(identity, `/\`) || identity == "." || identity == ".." {
		return fmt.Errorf("%s is a name, not a path (the value is not shown)", IdentityKey)
	}
	return nil
}

// WithIdentity is environ with FOMO_IDENTITY set to identity, for one command only: the process's own environment is not changed. An
// identity of "" gives nil, which a started command reads as "inherit the environment as it is".
func WithIdentity(environ []string, identity string) []string {
	if identity == "" {
		return nil
	}
	return append(slices.Clone(environ), IdentityKey+"="+identity)
}

// BaseFiles are the Factory's own settings and secrets files in the base's secrets folder, in the order Resolve reads
// them: settings.env, secrets.env and, with an identity, its own files secrets.<identity>.env and settings.<identity>.env.
// None when the machine has no base folder; an identity that is a path is refused, its value not shown.
func BaseFiles(system machinedir.System, identity string) ([]string, error) {
	shared, own, err := baseFiles(system, identity)
	return append(shared, own...), err
}

// baseFiles is BaseFiles split into the files every identity reads and the identity's own.
func baseFiles(system machinedir.System, identity string) (shared, own []string, err error) {
	if err := CheckIdentity(identity); err != nil {
		return nil, nil, err
	}
	dir, err := system.Secrets()
	if err != nil {
		return nil, nil, nil
	}
	shared = []string{filepath.Join(dir, "settings.env"), filepath.Join(dir, "secrets.env")}
	if identity != "" {
		own = []string{filepath.Join(dir, "secrets."+identity+".env"), filepath.Join(dir, "settings."+identity+".env")}
	}
	return shared, own, nil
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

// loadFile is one file's pairs, by the names fold gives; none when it is not there.
func loadFile(path string, fold func(string) string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, errors.Unwrap(err))
	}
	return parse(string(data), path, fold)
}
