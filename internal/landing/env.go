package landing

import (
	"context"
	"os"
	"os/user"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// CloneName and SuiteCloneName are the job's clones, in its folder: a whole-suite job never moves a PR job's.
const (
	CloneName      = "pr-test-work"
	SuiteCloneName = "jobs-work"
)

// SuiteFolder is where a whole-suite job leaves its answer (job.json and result.json), in the job's folder.
const SuiteFolder = "full-suite"

// AuditFolder is where a map caretaker job leaves its answer (job.json), in the job's folder.
const AuditFolder = "map-caretaker"

// Host is what the host says about its users.
type Host struct {
	EUID   func() int                           // -1 where the system has none
	Lookup func(name string) (uid int, ok bool) // the uid of a system user
}

// OSHost is this machine.
func OSHost() Host {
	return Host{EUID: os.Geteuid, Lookup: func(name string) (int, bool) {
		u, err := user.Lookup(name)
		if err != nil {
			return 0, false
		}
		uid, err := strconv.Atoi(u.Uid)
		return uid, err == nil
	}}
}

// Env is what a job works with. The Settings, the Release and the project commands are the installed release's: none
// is read from a pull request's tree.
type Env struct {
	Settings Settings
	Release  string // the installed release's checkout: where the settings were read, whose origin gives the clone's URL
	Dir      string // the job's folder: the request, the one-run settings, the clones
	// Factory is the folder holding the Factory's release where that is not Release (a product box, whose Release is the
	// product's clone): the tools its pods are read with are the ones that release pins. "" is Release.
	Factory string
	Git     Git
	Run     Runner
	Host    Host
	// Statuses reads the commit statuses of a commit, newest first.
	Statuses func(ctx context.Context, sha string) ([]githubapp.Status, error)
	// Environ is the process environment, as KEY=VALUE.
	Environ []string
	Say     func(string)
}

// NewEnv is the real thing for a release folder, a job folder and the settings read from the release.
func NewEnv(s Settings, release, dir string, statuses func(context.Context, string) ([]githubapp.Status, error), say func(string)) Env {
	return Env{Settings: s, Release: release, Dir: dir, Git: ExecGit, Run: ExecRunner, Host: OSHost(), Statuses: statuses, Environ: os.Environ(), Say: say}
}

func seconds(n int) time.Duration { return time.Duration(n) * time.Second }

// git is one git call under the host's limit for it.
func (e Env) git(ctx context.Context, dir string, args ...string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, seconds(e.Settings.Limits.Git))
	defer cancel()
	return e.Git(ctx, dir, args...)
}

// lookup is a setting of the process environment.
func (e Env) lookup(name string) (string, bool) {
	for _, kv := range e.Environ {
		if key, value, ok := strings.Cut(kv, "="); ok && key == name {
			return value, true
		}
	}
	return "", false
}
