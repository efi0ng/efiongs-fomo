package setup

import (
	"io/fs"
	"path"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// The Factory's own programs and the files they keep: their names are not a project's.
const (
	programPool         = "pod-pool"
	programCistore      = "cistore"
	programJobs         = "job-runner"
	programNeedsYou     = "needs-you"
	programLanding      = "landing"
	programReview       = "review"
	programMapCaretaker = "map-caretaker"
	programMapCheck     = "map-check" // the audit's `next` runs it by name

	poolEnvName    = "pool.env"
	poolKeyName    = "ssh_key"
	cistoreConfig  = "cistore.toml"
	onceName       = "settings.once.env"
	envName        = ".env"
	knownHostsName = "known_hosts"
	sshDirName     = ".ssh"
	gitConfigName  = ".gitconfig"
	// recordsState is the one StateDirectory both pool services name: systemd makes /var/lib/pod-records for the daemon user before either starts.
	recordsState  = "pod-records"
	recordsFolder = "ci-logs/pods" // where the log store service keeps the pods' records in the bucket
)

// layout is the box's paths, from the project's settings.
type layout struct{ *cibox.Box }

func (l layout) ci() string              { return l.Users.Daemon }
func (l layout) scope() string           { return l.Landing.ScopeUser }
func (l layout) pool(name string) string { return path.Join(l.Pool.Dir, name) }
func (l layout) cred(name string) string { return path.Join(l.CredsDir(), name) }
func (l layout) startPath() string       { return path.Join(l.Folders.Bin, programLanding) }
func (l layout) sshDir() string          { return l.SSHDir() }
func (l layout) knownHosts() string      { return l.KnownHosts() }
func (l layout) gitConfig() string       { return path.Join(l.Folders.Home, gitConfigName) }
func (l layout) scopeGitConfig() string  { return path.Join(l.Users.ScopeHome, gitConfigName) }
func (l layout) onceFile() string        { return path.Join(l.Folders.Home, onceName) }
func (l layout) poolConfig() string      { return l.pool(cibox.PoolConfigName) }
func (l layout) cistoreConfig() string   { return l.pool(cistoreConfig) }
func (l layout) needsYouConfig() string  { return l.cred("needs-you.toml") }
func (l layout) unit(service string) string {
	return path.Join("/etc/systemd/system", service+".service")
}
func (l layout) provisionUnitName() string { return l.Services.Provision + ".service" }
func (l layout) releasePoolConfig() string { return path.Join(l.Folders.App, l.Pool.Template) }
func (l layout) releaseKeys() string       { return path.Join(l.Folders.App, l.PC.CistoreConfig) }

// owned is a file or folder with the owner, group and mode the set-up gives it.
type owned struct {
	path, owner, group string
	mode               fs.FileMode
}

// folders and files are the table `own` applies after the last root write: every key and state file handed to the daemon user with its mode, and the
// folders they are in. Anything a start puts on the box is in it.
func (l layout) folders() []owned {
	ci, nats := l.ci(), l.poolGroup()
	return []owned{
		{l.Folders.Home, ci, ci, 0o711}, // the scope user reaches the landing clone below it, and lists nothing
		{l.sshDir(), ci, ci, 0o700},
		{l.Folders.Config, ci, ci, 0o700},
		{l.CredsDir(), ci, ci, 0o700},
		{l.Folders.Daemon, ci, ci, 0o755},
		{l.Folders.Review, ci, ci, 0o755},
		{l.Folders.Bin, ci, ci, 0o755},
		{l.Pool.Dir, ci, nats, 0o750},
	}
}

func (l layout) files() []owned {
	ci, nats := l.ci(), l.poolGroup()
	files := []owned{{l.HostFile(), ci, ci, 0o644}, {l.AppKey(), ci, ci, 0o600}}
	if l.Central == nil { // a product box lists its caretaker's place whether or not it names a key
		files = append(files, owned{l.CaretakerKey(), ci, ci, 0o600})
	} else {
		for _, k := range l.CaretakerKeys() {
			files = append(files, owned{k.OnBox, ci, ci, 0o600})
		}
	}
	files = append(files, []owned{
		{l.cred(brokerconf.AgentCred), ci, ci, 0o600},
		{l.cred(cibox.AgentKeyName), ci, ci, 0o600},
		{l.cred(cibox.PoolConfigName), ci, ci, 0o600},
		{path.Join(l.Folders.App, envName), ci, ci, 0o600},
		{l.SecretsFile(), ci, ci, 0o600},
		{l.SettingsFile(), ci, ci, 0o600},
		{l.onceFile(), ci, ci, 0o600},
	}...)
	for _, k := range l.RepoKeys() {
		files = append(files, owned{k.Key, ci, ci, 0o600})
	}
	return append(files, []owned{
		{l.knownHosts(), ci, ci, 0o644},
		{l.gitConfig(), ci, ci, 0o644},
		{l.pool(poolEnvName), ci, ci, 0o600},
		{l.pool(poolKeyName), ci, ci, 0o600},
		{l.pool(brokerconf.PoolCred), ci, ci, 0o600},
		{l.poolConfig(), ci, ci, 0o640},
		{l.pool(brokerconf.ConfigFile), ci, nats, 0o640}, // the broker reads its own settings
		{l.cistoreConfig(), ci, ci, 0o644},               // key names and paths only
		{l.pool(brokerconf.ServeCred), ci, ci, 0o600},
		{l.pool(brokerconf.DriverCred), ci, ci, 0o600},
		{l.IssuerSeed(), ci, ci, 0o600},
		{l.pool(brokerconf.JobsCred), ci, ci, 0o600}, // the job service's own login
		{l.JobCaller(), ci, ci, 0o600},
		{l.JobConfig(), ci, ci, 0o600},
		{l.pool(brokerconf.NeedsYouCred), ci, ci, 0o600},
		{l.needsYouConfig(), ci, ci, 0o600},
		{l.startPath(), ci, ci, 0o755},
	}...)
}

// poolGroup is the group of what the broker reads: the broker's, else, on a box with none, the daemon user's.
func (l layout) poolGroup() string {
	if l.Users.Broker == "" {
		return l.ci()
	}
	return l.Users.Broker
}

// jobDir is the folder the jobs run in: the Factory's or project's release, a product box's the product's clone.
func (l layout) jobDir() string {
	if l.Product != nil {
		return l.Product.Dir
	}
	return l.Folders.App
}

// caddyPath is the pinned pages server's program, in its versioned folder.
func (l layout) caddyPath(version string) string {
	return path.Join(l.Pages.ToolsDir, "caddy", version, "caddy")
}
