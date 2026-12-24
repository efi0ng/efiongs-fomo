// Package config is a dev pod's settings: the project's file (who the pod's session is, what is set up on it and which
// files it is given) and the machine's file (this machine's keys, logins and folders), read together. Every value is the
// project's or the machine's to give (nothing has a default, except where the key says), unknown keys are refused, and no
// secret is ever in either file: a secret file names an environment variable or a local file.
package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Harnesses are the sessions a pod can be brought up for.
var Harnesses = []string{"claude", "opencode"}

// Config is the dev-pod file.
type Config struct {
	SSHKeyFile     string   `toml:"ssh_key_file"`      // the caller's own private key, made when missing; its public key goes on the pod
	PoolSSHKeyFile string   `toml:"pool_ssh_key_file"` // the pool's private key: `up` logs in with it first, as root (it is the only key a new pod holds)
	WorkUser       string   `toml:"work_user"`         // the pod user the session runs as: never root
	WaitMinutes    int      `toml:"wait_minutes"`      // how long `up` waits for a pod
	IdleMinutes    int      `toml:"idle_minutes"`      // idle this long with nothing unpushed, and the pod goes
	Repos          []string `toml:"repos"`             // absolute paths on the pod; the look reads each and all its worktrees
	IdleIgnore     []string `toml:"idle_ignore"`       // names of the work user's programs that are no work: the harness, its servers, shells
	// IdleIgnoreChildren are those of IdleIgnore that run commands of their own with nobody working (a terminal server).
	IdleIgnoreChildren []string          `toml:"idle_ignore_children"`
	SetupSeconds       int               `toml:"setup_seconds"`
	UpdateSeconds      int               `toml:"update_seconds"` // with `--latest`
	Commands           Commands          `toml:"commands"`
	CloneFrom          map[string]string `toml:"clone_from"` // a repository's name to the address ("owner/name") its missing clone comes from; the caller's own origin when left out
	SecretFiles        []SecretFile      `toml:"secret_files"`
	Pool               Pool              `toml:"pool"`
	Report             *Report           `toml:"report"`    // absent: the pod does not report
	Progress           *Progress         `toml:"progress"`  // absent: the pod sends no progress entries (it needs [report]: the session that holds the login)
	NeedsYou           *NeedsYou         `toml:"needs_you"` // absent: the pod sends no questions to the owner (it needs [report]: the session that holds the login)
	NeverSend          NeverSend         `toml:"never_send"`

	// The machine's facts, which the machine file holds (a project file may hold them too).
	StateDir    string            `toml:"state_dir"`     // the folder for the records of pods, feeds and known hosts; the user config folder's dev-pod when empty
	PaidKeyFile string            `toml:"paid_key_file"` // the file of the paid model key
	PaidKeyName string            `toml:"paid_key_name"` // the key's name in that file
	Files       map[string]string `toml:"files"`         // names for local files, which a secret file's path may use

	FeedDir        string      `toml:"feed_dir"`         // the folder of the feed records the Monitor's renewals read
	KnownHostsFile string      `toml:"known_hosts_file"` // the file the pods' host keys are pinned in
	ModelLogin     *ModelLogin `toml:"model_login"`      // absent: no model login is delivered
	Targets        []Target    `toml:"-"`                // the machine file's [[targets]]: ssh machines that are no pool pod
	Session        *Session    `toml:"session"`          // the project's: what the pod's session is given

	// ProjectConfig is factory.toml's [dev_pod] config that found the project's file ("" when --config named it): the session starts in the clone whose factory.toml names the same. Not a key.
	ProjectConfig string `toml:"-"`

	// Notes are what Load skipped, a line each. Not a key.
	Notes []string `toml:"-"`
}

// Commands run on the pod as the work user, with bash. A command's own failure is a nonzero exit.
type Commands struct {
	Setup  string         `toml:"setup"`  // optional: makes the pod ready (the clone, the settings, the folders); left out, the product's own setup hook does
	Update UpdateCommands `toml:"update"` // for `--latest`: one command for each harness it can bring up
}

// UpdateCommands is the update command of each harness. A retired harness's entry may be any value (a string or a table):
// it is kept, empty, so that Load can warn once and drop it.
type UpdateCommands map[string]string

// UnmarshalTOML reads the table: a string for each harness, and anything for the retired "pi".
func (u *UpdateCommands) UnmarshalTOML(data any) error {
	table, ok := data.(map[string]any)
	if !ok {
		return fmt.Errorf("commands.update must be a table of commands, one for each harness")
	}
	out := make(UpdateCommands, len(table))
	for harness, v := range table {
		s, isString := v.(string)
		if !isString && harness != "pi" {
			return fmt.Errorf("commands.update.%s must be a string", harness)
		}
		out[harness] = s
	}
	*u = out
	return nil
}

// Pool is how to reach the pod pool's broker: the agents' login (request, release) and the monitor's (list).
type Pool struct {
	URL                    string `toml:"url"`
	CredentialsFile        string `toml:"credentials_file"`
	MonitorCredentialsFile string `toml:"monitor_credentials_file"`
}

// Report is how a pod's guard reports its state to whoever watches the pods, through cistore: `up` asks the broker (with
// the driver login, from this machine) for a job token named for the pod, and puts it where only root can read it.
type Report struct {
	Broker                string `toml:"broker"`                  // the broker's address as the pod reaches it (its tailnet address), and this machine too
	DriverCredentialsFile string `toml:"driver_credentials_file"` // the driver login that may ask for tokens
	Kind                  string `toml:"kind"`                    // a report-only kind of cistore serve
	Cistore               string `toml:"cistore"`                 // cistore on the pod; DefaultCistore when empty
	Status                string `toml:"status"`                  // optional: a command that prints one JSON line, run as the work user
	Usage                 string `toml:"usage"`                   // optional: a command that prints one JSON line of kind usage, run as the work user and sent apart from the report
}

// NeedsYou is how a pod's guard keeps the owner's list of what waits on them: it runs `needs-you sync` as the work user, its
// broker calls going through cistore's session (root's), and keeps a pod with an unanswered question past idle_minutes.
type NeedsYou struct {
	Binary         string `toml:"binary"`          // needs-you on the pod; DefaultNeedsYou when empty
	File           string `toml:"file"`            // the pod's needs-you file: source = "pod.<id>" and a state_dir the work user may write; no [broker] is read
	EverySeconds   int    `toml:"every_seconds"`   // how often `sync` runs
	TimeoutSeconds int    `toml:"timeout_seconds"` // a run is stopped after this; it must leave sync's wait of up to 60 s to type an answer
	KeepHours      int    `toml:"keep_hours"`      // a pod with an unanswered question is kept this long idle (the pool's own limit is the hard one)
}

// Progress is where a pod's session leaves the notes of a plan's log: the guard scans each file there with gitleaks and
// sends it through cistore's session (root's), which the relay in `cistore serve` stores; the pod never holds a bucket key.
type Progress struct {
	Spool    string `toml:"spool"`    // an absolute path on the pod, a folder the work user may write
	Gitleaks string `toml:"gitleaks"` // optional: gitleaks on the pod; the one on root's path when empty
}

// DefaultNeedsYou is where the project's image holds needs-you.
const DefaultNeedsYou = "/usr/local/bin/needs-you"

// BinaryPath is needs-you on the pod.
func (n NeedsYou) BinaryPath() string {
	if n.Binary == "" {
		return DefaultNeedsYou
	}
	return n.Binary
}

// minNeedsTimeout leaves the typing's wait of 60 s room to finish, and the calls before and after it.
const minNeedsTimeout = 90

// DefaultCistore is where the project's image holds cistore.
const DefaultCistore = "/usr/local/bin/cistore"

// CistorePath is cistore on the pod.
func (r Report) CistorePath() string {
	if r.Cistore == "" {
		return DefaultCistore
	}
	return r.Cistore
}

var (
	nameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	progRe = regexp.MustCompile(`^[A-Za-z0-9._+:-]+$`)
	idRe   = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	envRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	pathRe = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)
)

// Validate names the first value that is missing or not usable.
func (c Config) Validate() error {
	for name, v := range map[string]string{"ssh_key_file": c.SSHKeyFile, "pool_ssh_key_file": c.PoolSSHKeyFile, "work_user": c.WorkUser,
		"pool.url": c.Pool.URL, "pool.credentials_file": c.Pool.CredentialsFile,
		"pool.monitor_credentials_file": c.Pool.MonitorCredentialsFile} {
		if v == "" {
			return fmt.Errorf("%s is needed", name)
		}
	}
	for name, v := range map[string]int{"wait_minutes": c.WaitMinutes, "idle_minutes": c.IdleMinutes, "setup_seconds": c.SetupSeconds, "update_seconds": c.UpdateSeconds} {
		if v <= 0 {
			return fmt.Errorf("%s is needed and must be above 0", name)
		}
	}
	if !nameRe.MatchString(c.WorkUser) || c.WorkUser == "root" {
		return errors.New("work_user is a user name (letters, digits, . _ -), never root")
	}
	if err := validateCloneFrom("", c.CloneFrom); err != nil {
		return err
	}
	if len(c.Repos) == 0 {
		return errors.New("repos is needed: the repositories the look reads")
	}
	for _, r := range c.Repos {
		if !pathRe.MatchString(r) || strings.Contains(r, "..") {
			return fmt.Errorf("repos: %q is not an absolute plain path on the pod (letters, digits, . _ - and /, no ..)", r)
		}
	}
	for _, n := range c.IdleIgnore {
		if !progRe.MatchString(n) {
			return fmt.Errorf("idle_ignore: %q is not a program name", n)
		}
	}
	for _, n := range c.IdleIgnoreChildren {
		if !slices.Contains(c.IdleIgnore, n) {
			return fmt.Errorf("idle_ignore_children: %q is not in idle_ignore", n)
		}
	}
	for h := range c.Commands.Update {
		if !Known(h) {
			return fmt.Errorf("commands.update.%s: not a harness (%s)", h, strings.Join(Harnesses, ", "))
		}
	}
	if c.Report != nil {
		if err := c.Report.validate(); err != nil {
			return err
		}
	}
	if c.Progress != nil {
		if err := c.validateProgress(); err != nil {
			return err
		}
	}
	if c.NeedsYou != nil {
		if err := c.validateNeedsYou(); err != nil {
			return err
		}
	}
	if err := c.validateSecretFiles(); err != nil {
		return err
	}
	if err := c.validateLogins(); err != nil {
		return err
	}
	if err := c.validateTargets(); err != nil {
		return err
	}
	return c.NeverSend.validate()
}

func (c Config) validateProgress() error {
	if c.Report == nil {
		return errors.New("[progress] needs [report]: the relay is reached through cistore's session")
	}
	for name, v := range map[string]string{"progress.spool": c.Progress.Spool, "progress.gitleaks": c.Progress.Gitleaks} {
		if (v != "" || name == "progress.spool") && (!pathRe.MatchString(v) || strings.Contains(v, "..")) {
			return fmt.Errorf("%s: %q is not an absolute plain path on the pod", name, v)
		}
	}
	return nil
}

func (c Config) validateNeedsYou() error {
	n := c.NeedsYou
	if c.Report == nil {
		return errors.New("[needs_you] needs [report]: the broker is reached through cistore's session")
	}
	for name, v := range map[string]string{"needs_you.file": n.File, "needs_you.binary": n.Binary} {
		if (v != "" || name == "needs_you.file") && (!pathRe.MatchString(v) || strings.Contains(v, "..")) {
			return fmt.Errorf("%s: %q is not an absolute plain path on the pod", name, v)
		}
	}
	if n.EverySeconds < 30 {
		return errors.New("needs_you.every_seconds is needed and must be at least 30")
	}
	if n.TimeoutSeconds < minNeedsTimeout {
		return fmt.Errorf("needs_you.timeout_seconds is needed and must be at least %d: `sync` may wait 60 s to type an answer", minNeedsTimeout)
	}
	if n.KeepHours <= 0 || time.Duration(n.KeepHours)*time.Hour < c.Idle() {
		return errors.New("needs_you.keep_hours is needed and must not be shorter than idle_minutes")
	}
	return nil
}

func (r Report) validate() error {
	for name, v := range map[string]string{"report.broker": r.Broker, "report.driver_credentials_file": r.DriverCredentialsFile, "report.kind": r.Kind} {
		if v == "" {
			return fmt.Errorf("%s is needed when the file has [report]", name)
		}
	}
	if !idRe.MatchString(r.Kind) {
		return errors.New("report.kind is a kind name (lower-case letters, digits and -)")
	}
	if r.Cistore != "" && (!pathRe.MatchString(r.Cistore) || strings.Contains(r.Cistore, "..")) {
		return fmt.Errorf("report.cistore: %q is not an absolute plain path on the pod", r.Cistore)
	}
	return nil
}

// Known is whether a harness is one a pod can be brought up for.
func Known(harness string) bool {
	for _, h := range Harnesses {
		if h == harness {
			return true
		}
	}
	return false
}

// SafeName is whether a plan can be part of a pod's name and a shell word.
func SafeName(s string) bool { return nameRe.MatchString(s) }

func (c Config) Wait() time.Duration { return time.Duration(c.WaitMinutes) * time.Minute }
func (c Config) Idle() time.Duration { return time.Duration(c.IdleMinutes) * time.Minute }
