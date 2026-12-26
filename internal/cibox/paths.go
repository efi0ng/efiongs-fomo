package cibox

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// The names of the files the Factory's own programs keep on the box and on this computer: never a project's.
const (
	SettingsName   = "settings.env"
	SecretsName    = "secrets.env"
	ToolsName      = "tools.json"
	JobConfigName  = "job-runner.toml"
	JobCallerName  = "jobcaller.json"
	PoolConfigName = "pod-pool.toml"
	MonitorLogin   = "monitor.json"
	IssuerSeedName = "cistore-issuer.seed"
	AgentKeyName   = "agent_ssh_key"
	AppKeyName     = "github-app.pem"
	CaretakerName  = "github-app-caretaker.pem"
	PagesKeyName   = "pages_read"
	CaddySocket    = "caddy.sock"
	// AppKeyEntry is the name the GitHub App's key file has in the dev pod's [files].
	AppKeyEntry = "app_key"
)

// TrialProgram is where a trial start puts its own set-up program on a box: root's. A product's script, and a central
// Droplet's provisioning, run it when it is there.
const TrialProgram = "/root/ci-box-trial"

// What a settings file that leaves out `[pc] folder`, `[users] sudoers` or `[pc] deploy_key_file` gets: the Factory's own names, never a project's.
const (
	DefaultPCFolder      = "efiongs-fomo-ci"
	DefaultSudoers       = "/etc/sudoers.d/efiongs-fomo-ci"
	DefaultDeployKeyFile = ".ssh/efiongs-fomo-ci-deploy"
	// DefaultClaudeTokenFile is the Claude token's file in the Factory's logins folder (the Monitor writes it, internal/monitor/logins),
	// for a `[dev_pod]` that names a model and no file. Its field is the pod's DefaultClaudeTokenField when the project names none.
	DefaultClaudeTokenFile = "claude.json"
)

// withDefaults is the settings with the three optional names filled in where the file left them out; a name the file
// writes empty is refused, as it was when the keys were required.
func (s Settings) withDefaults(md toml.MetaData) (Settings, error) {
	for _, n := range []struct {
		table, key string
		value      *string
		def        string
	}{
		{"pc", "folder", &s.PC.Folder, DefaultPCFolder},
		{"users", "sudoers", &s.Users.Sudoers, DefaultSudoers},
		{"pc", "deploy_key_file", &s.PC.DeployKeyFile, DefaultDeployKeyFile},
	} {
		switch {
		case !md.IsDefined(n.table, n.key):
			*n.value = n.def
		case strings.TrimSpace(*n.value) == "":
			return s, fmt.Errorf("%s.%s is empty", n.table, n.key)
		}
	}
	return s, nil
}

// SettingsFile is the box's own settings, which `settings set` changes.
func (s Settings) SettingsFile() string { return path.Join(s.Folders.Home, SettingsName) }

// SecretsFile is the box's secrets.
func (s Settings) SecretsFile() string { return path.Join(s.Folders.Home, SecretsName) }

// OnceFile is the settings only the box's next landing reads, which the landing takes and deletes.
func (s Settings) OnceFile() string { return path.Join(s.Folders.Home, landing.OnceName) }

// SweepSetting is whether name is a schedule's period.
func (s Settings) SweepSetting(name string) bool {
	for _, sw := range s.Sweeps {
		if sw.Setting == name {
			return true
		}
	}
	return false
}

// HostFile is the daemon user's host file, where `fomo-agents` run as that user (HOME is its home) reads the Factory's choice.
func (s Settings) HostFile() string { return machinedir.LinuxHostFile(s.Folders.Home) }

// ToolsFile is the daemon's note of the tooling it runs.
func (s Settings) ToolsFile() string { return path.Join(s.Folders.Daemon, ToolsName) }

// AppKey and CaretakerKey are the GitHub App's key files on the box: the daemon user's own.
func (s Settings) AppKey() string       { return path.Join(s.Folders.Home, AppKeyName) }
func (s Settings) CaretakerKey() string { return path.Join(s.Folders.Home, CaretakerName) }

// PoolEnvFile is the pool service's own file of its providers' keys.
func (s Settings) PoolEnvFile() string { return path.Join(s.Pool.Dir, "pool.env") }

// SSHDir and KnownHosts are the daemon user's ssh folder and its known hosts file.
func (s Settings) SSHDir() string     { return path.Join(s.Folders.Home, ".ssh") }
func (s Settings) KnownHosts() string { return path.Join(s.SSHDir(), "known_hosts") }

// SSHCommand is a clone's core.sshCommand: the box's deploy key and the pinned host key.
func (b *Box) SSHCommand() string { return b.SSHCommandFor(b.Landing.DeployKey) }

// SSHCommandFor is SSHCommand with the key file key, one repository's own.
func (b *Box) SSHCommandFor(key string) string {
	return "ssh -i " + key + " -o IdentitiesOnly=yes -o UserKnownHostsFile=" + b.KnownHosts()
}

// EnvFile is the project clone's .env, which names the box's two files.
func (s Settings) EnvFile() string { return path.Join(s.Folders.App, ".env") }

// DaemonFile is the landing daemon's file.
func (s Settings) DaemonFile() string {
	return path.Join("/etc/landing/daemons", s.Daemon.Name+".toml")
}

// CredsDir is the daemon user's credentials folder on the box: the setting, else `<config>/<[pc] folder>`, which is what every live box has.
func (s Settings) CredsDir() string {
	if s.Folders.Credentials != "" {
		return s.Folders.Credentials
	}
	return path.Join(s.Folders.Config, s.PC.Folder)
}

// Program is where a pinned program is on the box.
func (s Settings) Program(name string) string { return path.Join(s.Programs.Dir, name) }

// JobConfig and JobCaller are the job service's config and the login its callers use.
func (s Settings) JobConfig() string { return path.Join(s.CredsDir(), JobConfigName) }
func (s Settings) JobCaller() string { return path.Join(s.CredsDir(), JobCallerName) }

// IssuerSeed is the log store service's token key seed.
func (s Settings) IssuerSeed() string { return path.Join(s.Pool.Dir, IssuerSeedName) }

// Paths of the pages part, which the settings must have.
func (p Pages) Key() string       { return path.Join(p.Home, ".ssh", PagesKeyName) }
func (p Pages) Caddyfile() string { return path.Join(p.ConfigDir, "Caddyfile") }
func (p Pages) Socket() string    { return path.Join(p.SocketDir, CaddySocket) }

// reader is a Tailscale login: never a character the pages server's matcher or its quotes would read as more.
var reader = regexp.MustCompile(`^[A-Za-z0-9._@+-]+$`)

// ValidReader is whether the text is a login the pages server may be given.
func ValidReader(login string) bool { return reader.MatchString(login) }
