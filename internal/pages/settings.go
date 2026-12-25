// Package pages publishes agent pages (.html, .md) to a project's pages repository and gives their links.
package pages

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// SettingsName is the settings file, found from the current folder upward.
const SettingsName = "efiongs-fomo-pages.toml"

// Settings are the project's pages settings.
type Settings struct {
	Team       string
	Repository string
	Base       string // without a trailing slash
	Helper     string // git credential helper command with {checkout} filled; may be empty
	Root       string // the settings file's folder
}

func findSettings(start string) (string, error) {
	for dir := start; ; {
		path := filepath.Join(dir, SettingsName)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", notPublished("no %s in %s or above", SettingsName, start)
		}
		dir = parent
	}
}

// falsy is Python's truth test, which the settings file's helper has always been read by: 0, false and [] mean none.
func falsy(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Map:
		return rv.Len() == 0
	case reflect.Bool:
		return !rv.Bool()
	case reflect.Int, reflect.Int64:
		return rv.Int() == 0
	case reflect.Float64:
		return rv.Float() == 0
	}
	return false
}

// Env is where the machine's settings are read and which program is the built-in credential helper. The zero value is
// this process: its environment, the user's home and its own path. A non-nil Environ is the whole environment, so a
// test reads no real settings.env.
type Env struct {
	Environ []string
	Home    string
	Program string
}

func (e Env) source(checkout string) secretfile.Source {
	if e.Environ == nil {
		home, _ := os.UserHomeDir()
		return secretfile.Source{Checkout: checkout, Environ: os.Environ(), Home: home}
	}
	return secretfile.Source{Checkout: checkout, Environ: e.Environ, Home: e.Home}
}

func (e Env) program() string {
	if e.Program != "" {
		return e.Program
	}
	p, _ := os.Executable()
	return p
}

// The machine's keys for the two private values, which the committed file leaves out.
const (
	repositoryKey = "PAGES_REPOSITORY"
	baseKey       = "PAGES_BASE"
)

// Load reads the settings found from start upward, with this process's own machine.
func Load(start string) (*Settings, error) { return LoadWith(start, Env{}) }

// LoadWith is Load with the machine read through env: a repository or base the file lacks comes from the lookup of the
// file's folder (not the current one); a value in the file wins.
func LoadWith(start string, env Env) (*Settings, error) {
	start, err := filepath.Abs(start)
	if err != nil {
		return nil, notPublished("cannot read the current folder: %v", err)
	}
	if real, err := filepath.EvalSymlinks(start); err == nil {
		start = real
	}
	path, err := findSettings(start)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if _, err := toml.DecodeFile(path, &data); err != nil {
		return nil, notPublished("cannot read %s: %v", SettingsName, err)
	}
	root := filepath.Dir(path)
	value := func(k string) string {
		s, _ := data[k].(string)
		return s
	}
	var machine *secretfile.Values
	for _, k := range []struct{ file, key string }{{"repository", repositoryKey}, {"base", baseKey}} {
		// Only an omitted or empty key falls back; a mistyped one stays missing, so it is refused by name.
		if raw, present := data[k.file]; present && raw != "" {
			continue
		}
		if machine == nil {
			if machine, err = secretfile.Resolve(env.source(root)); err != nil {
				return nil, notPublished("cannot read the machine's settings: %v", err)
			}
		}
		if v := machine.Get(k.key); v != "" {
			data[k.file] = v
		}
	}
	var missing []string
	for _, k := range []string{"team", "repository", "base"} {
		if value(k) == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		reason := fmt.Sprintf("%s lacks %s", SettingsName, strings.Join(missing, ", "))
		if missing[0] != "team" || len(missing) > 1 {
			reason += "; set " + repositoryKey + " and " + baseKey + " in the Factory's settings.env"
		}
		return nil, notPublished("%s", reason)
	}
	team := value("team")
	if !part.MatchString(team) {
		return nil, notPublished("%s: team is not a folder name", SettingsName)
	}
	helper := ""
	_, named := data["credential_helper"]
	if raw := data["credential_helper"]; !falsy(raw) {
		h, ok := raw.(string)
		if !ok {
			return nil, notPublished("%s: credential_helper is not a command (text)", SettingsName)
		}
		if strings.Contains(h, "{python}") {
			return nil, notPublished("%s: credential_helper names {python}, which is no longer filled; name the command itself", SettingsName)
		}
		helper = strings.ReplaceAll(h, "{checkout}", shellQuote(filepath.ToSlash(root)))
	}
	if !named {
		helper = builtinHelper(env.program(), data["repository"].(string), root)
	}
	return &Settings{
		Team:       team,
		Repository: data["repository"].(string),
		Base:       strings.TrimRight(data["base"].(string), "/"),
		Helper:     helper,
		Root:       root,
	}, nil
}

// shellQuote quotes as Python's shlex.quote does: git runs the helper through its own posix shell on every system.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		if !(r < 0x80 && (r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			strings.ContainsRune("@%+=:,./-", r))) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// builtinHelper is the credential helper for a file that names none: this program's own `credential` command, asking
// the App the settings folder names for a token for the pages repository. A repository that is no github.com address
// (a local one) needs none.
func builtinHelper(program, repository, root string) string {
	repo, err := githubapp.RepoFromRemote(repository)
	if err != nil || program == "" {
		return ""
	}
	return strings.Join([]string{shellQuote(filepath.ToSlash(program)), "credential", "--repo", shellQuote(repo),
		"--settings-from", shellQuote(filepath.ToSlash(root))}, " ")
}
