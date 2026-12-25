// Package settings reads the Monitor's one settings file on the computer: the projects it watches (each with its repository, checkout
// folder and whether it lands through the Factory's landing), the folders and files of logins and secrets, the daily limits and the
// Droplet's name. A key the file does not know is refused by name. Nothing here is a project's own fact: pod name beginnings, bots and
// markers are read from each project's checkout (package project), never written twice.
package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

// FileName is the settings file's name in the Monitor's folder below the user's settings folder.
const FileName = "monitor.toml"

// DefaultPath is where the file is when no path is given: the user's settings folder on each system (the config folder of
// os.UserConfigDir: AppData on Windows, Application Support on a Mac, ~/.config elsewhere).
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("this user has no settings folder for the Monitor's file: %w", err)
	}
	return filepath.Join(dir, "efiongs-fomo", "monitor", FileName), nil
}

// Project is one product line the Monitor shows.
type Project struct {
	Name       string `toml:"name"`       // what the window calls it; unique
	Repository string `toml:"repository"` // owner/name on GitHub; unique
	Checkout   string `toml:"checkout"`   // the project's main checkout, which holds its factory.toml
	Landing    *bool  `toml:"landing"`    // whether the project lands through the Factory's landing
	// Identity is the FOMO_IDENTITY (a name) every command the Monitor runs for this project gets; none keeps the Monitor's environment.
	Identity string `toml:"identity" optional:"true"`
}

// Limits are the daily limits in US dollars; a limit left out is not set.
type Limits struct {
	Spend float64 `toml:"spend_usd" optional:"true"` // pods and everything but models
	Model float64 `toml:"model_usd" optional:"true"` // model use
}

// File is the settings file as written. Every key is optional except the projects.
type File struct {
	// LoginFolder holds the ChatGPT and Claude logins where they are now; they are never copied.
	LoginFolder string `toml:"login_folder" optional:"true"`
	// SecretsFiles are dotenv files in order, a later one winning; `~` and %NAME% are expanded.
	SecretsFiles []string `toml:"secrets_files" optional:"true"`
	// BrokerLoginFolder holds the pool broker's login for the Monitor (monitor.json and pod-pool.toml) and, where `dev-pod` writes them
	// (its feed_dir), the feed records of the pods and accounts whose ChatGPT login the Monitor renews. Not the login folder.
	BrokerLoginFolder string `toml:"broker_login_folder" optional:"true"`
	// Droplet is the CI box's name, read over SSH.
	Droplet     string    `toml:"droplet" optional:"true"`
	DailyLimits *Limits   `toml:"daily_limits"`
	Projects    []Project `toml:"project"`
}

// Settings are the file with its paths expanded.
type Settings struct {
	File
	// Path is the file they were read from.
	Path string
	// Default says which of the three keys the file left out, so the Factory's default stands in its place.
	Default Defaults
}

// Defaults marks each key whose value is the Factory's default folder or files, not one the file names.
type Defaults struct {
	LoginFolder, SecretsFiles, BrokerLoginFolder bool
}

// Env is the computer the paths are expanded for.
type Env struct {
	Environ []string // KEY=VALUE, as os.Environ
	Home    string
}

// HostEnv is this process's.
func HostEnv() Env {
	home, _ := os.UserHomeDir()
	return Env{Environ: os.Environ(), Home: home}
}

var repositoryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

// Load reads and checks the file: an unknown key, a value of the wrong kind or a path that is not absolute is refused by name. What
// is wrong with the projects themselves (a project twice, a missing checkout, prefixes that overlap) is for the check, which names
// every one.
func Load(path string, env Env) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Settings{}, fmt.Errorf("the settings file %s cannot be read: %w", path, errors.Unwrap(err))
	}
	var f File
	md, err := tomlstrict.DecodeMeta(string(data), path, &f)
	if err != nil {
		return Settings{}, valueSafe(path, err)
	}
	s := Settings{File: f, Path: path}
	var problems []string
	expand := func(key string, p *string) {
		if *p == "" {
			return
		}
		out, err := expandOne(*p, env)
		if err != nil {
			problems = append(problems, key+": "+err.Error())
			return
		}
		*p = out
	}
	expand("login_folder", &s.LoginFolder)
	expand("broker_login_folder", &s.BrokerLoginFolder)
	for i := range s.SecretsFiles {
		expand(fmt.Sprintf("secrets_files[%d]", i+1), &s.SecretsFiles[i])
	}
	for i := range s.Projects {
		p := &s.Projects[i]
		label := fmt.Sprintf("project %d", i+1)
		if p.Name != "" {
			label = "project " + p.Name
		}
		for key, empty := range map[string]bool{"name": p.Name == "", "repository": p.Repository == "", "checkout": p.Checkout == ""} {
			if empty {
				problems = append(problems, fmt.Sprintf("%s: %s is missing", label, key))
			}
		}
		if p.Landing == nil {
			problems = append(problems, fmt.Sprintf("%s: landing is missing (true or false)", label))
		}
		if p.Repository != "" && !repositoryName.MatchString(p.Repository) {
			problems = append(problems, fmt.Sprintf("%s: repository is not owner/name (the value is not shown)", label))
		}
		expand(label+": checkout", &p.Checkout)
		if err := secretfile.CheckIdentity(p.Identity); err != nil {
			problems = append(problems, fmt.Sprintf("%s: identity: %v", label, err))
		}
	}
	if err := s.applyDefaults(env, md); err != nil {
		problems = append(problems, err.Error())
	}
	if len(s.Projects) == 0 {
		problems = append(problems, "no [[project]] is listed")
	}
	if l := s.DailyLimits; l != nil && (l.Spend < 0 || l.Model < 0) {
		problems = append(problems, "daily_limits: a limit is below 0")
	}
	if len(problems) > 0 {
		return Settings{}, fmt.Errorf("%s: %s", path, strings.Join(problems, "; "))
	}
	return s, nil
}

// applyDefaults fills each of the three keys the file leaves out (a key written empty stays as written: it turns that reader
// off) from the Factory's folders on this computer: the logins folder, the base's settings and secrets files, and the CI folder
// for the broker's login. A default folder that is not there is not a mistake: the readings say there is no login. A
// computer with no base folder keeps the key empty.
func (s *Settings) applyDefaults(env Env, md toml.MetaData) error {
	system := machinedir.System{GOOS: runtime.GOOS, Home: func() (string, error) { return env.Home, nil },
		Getenv: machinedir.Lookup(runtime.GOOS, env.Environ)}
	if !md.IsDefined("login_folder") {
		if dir, err := system.Logins(); err == nil {
			s.LoginFolder, s.Default.LoginFolder = dir, true
		}
	}
	if !md.IsDefined("secrets_files") {
		files, err := secretfile.BaseFiles(system, system.Getenv(secretfile.IdentityKey))
		if err != nil {
			return err
		}
		if len(files) > 0 {
			s.SecretsFiles, s.Default.SecretsFiles = files, true
		}
	}
	if !md.IsDefined("broker_login_folder") {
		if dir, err := system.CI(); err == nil {
			s.BrokerLoginFolder, s.Default.BrokerLoginFolder = dir, true
		}
	}
	return nil
}

// expandOne expands `~` and %NAME% in one path and holds the result to an absolute one.
func expandOne(p string, env Env) (string, error) {
	out := secretfile.Paths(p, env.Environ, env.Home)
	if len(out) != 1 {
		return "", errors.New("is not one path")
	}
	if !filepath.IsAbs(out[0]) {
		return "", errors.New("is not an absolute path (a leading ~ and %NAME% are expanded)")
	}
	return out[0], nil
}

// valueSafe names where a TOML parse error is (file, line, key) and never its text, which can quote the value that was wrong (a value in
// this file can be a secret, and the refusal reaches the update's log and the Last update row).
func valueSafe(path string, err error) error {
	var pe toml.ParseError
	if !errors.As(err, &pe) {
		return err
	}
	where := fmt.Sprintf("%s: line %d", path, pe.Position.Line)
	if pe.LastKey != "" {
		where += fmt.Sprintf(" (key %s)", pe.LastKey)
	}
	return fmt.Errorf("%s is not valid TOML (the value is not shown)", where)
}
