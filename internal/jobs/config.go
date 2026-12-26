package jobs

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/BurntSushi/toml"
)

var (
	kindRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	idRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
)

// Config is the project's job file. Every limit is the project's to give: nothing here has a default.
type Config struct {
	GraceSeconds int    `toml:"grace_seconds"` // after the interrupt, a job has this long before it is killed
	LogDir       string `toml:"log_dir"`       // each job's output goes to <log_dir>/<id>.log
	Box          string `toml:"box"`           // the product box the service is on, whose subjects and bucket it takes; "" is the central Droplet

	Broker Broker          `toml:"broker"`
	Kinds  map[string]Kind `toml:"kinds"`
}

// Broker is how the service and its callers reach the broker.
type Broker struct {
	URL             string `toml:"url"`
	CredentialsFile string `toml:"credentials_file"`
}

// Kind is one job a caller may start. A start names the kind and may add only arguments listed in Args, each exactly as
// listed, or matching a pattern of ArgsMatch as a whole; the command and its folder are never the caller's.
type Kind struct {
	Command          []string `toml:"command"` // the program and its fixed arguments
	Dir              string   `toml:"dir"`     // its working folder
	TimeLimitSeconds int      `toml:"time_limit_seconds"`
	Args             []string `toml:"args"`
	ArgsMatch        []string `toml:"args_match"` // regular expressions, each matched against a whole argument
}

// LoadConfig reads a job file and refuses unknown keys and missing or unusable values.
func LoadConfig(path string) (Config, error) {
	var c Config
	meta, err := toml.DecodeFile(path, &c)
	if err != nil {
		return Config{}, err
	}
	if keys := meta.Undecoded(); len(keys) > 0 {
		return Config{}, fmt.Errorf("%s: unknown key %s", path, keys[0])
	}
	if err := c.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Validate refuses a file with a limit left out or no kind.
func (c Config) Validate() error {
	if c.GraceSeconds <= 0 {
		return errors.New("grace_seconds is needed and must be above 0")
	}
	if c.LogDir == "" {
		return errors.New("log_dir is needed")
	}
	if c.Box != "" && !ValidBox(c.Box) {
		return fmt.Errorf("box %q is not a host name (lower-case letters, digits and -)", c.Box)
	}
	if len(c.Kinds) == 0 {
		return errors.New("no [kinds.NAME] table")
	}
	for name, k := range c.Kinds {
		switch {
		case !kindRe.MatchString(name):
			return fmt.Errorf("kind %q: the name is lower-case letters, digits and -, starting with a letter", name)
		case len(k.Command) == 0 || k.Command[0] == "":
			return fmt.Errorf("kind %q: command is needed", name)
		case k.Dir == "":
			return fmt.Errorf("kind %q: dir is needed", name)
		case k.TimeLimitSeconds <= 0:
			return fmt.Errorf("kind %q: time_limit_seconds is needed and must be above 0", name)
		}
		for _, pattern := range k.ArgsMatch {
			if _, err := wholeMatch(pattern); err != nil {
				return fmt.Errorf("kind %q: args_match %q does not compile: %w", name, pattern, err)
			}
		}
	}
	return nil
}

func (c Config) grace() time.Duration { return time.Duration(c.GraceSeconds) * time.Second }

func (k Kind) limit() time.Duration { return time.Duration(k.TimeLimitSeconds) * time.Second }

// wholeMatch compiles pattern so that it matches only a whole argument: a part of one never passes.
func wholeMatch(pattern string) (*regexp.Regexp, error) {
	return regexp.Compile(`\A(?:` + pattern + `)\z`)
}

// allows is whether every argument is one the kind lists or matches, as a whole, one of its patterns.
func (k Kind) allows(args []string) (string, bool) {
	patterns := make([]*regexp.Regexp, 0, len(k.ArgsMatch))
	for _, p := range k.ArgsMatch {
		if re, err := wholeMatch(p); err == nil { // Validate refused the others at load
			patterns = append(patterns, re)
		}
	}
	for _, a := range args {
		ok := slices.Contains(k.Args, a)
		for _, re := range patterns {
			ok = ok || re.MatchString(a)
		}
		if !ok {
			return a, false
		}
	}
	return "", true
}
