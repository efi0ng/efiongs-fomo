package cibox

import (
	"path"
	"regexp"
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
	PagesKeyName   = "pages_read"
	CaddySocket    = "caddy.sock"
)

// SettingsFile is the box's own settings, which `settings set` changes.
func (s Settings) SettingsFile() string { return path.Join(s.Folders.Home, SettingsName) }

// SecretsFile is the box's secrets.
func (s Settings) SecretsFile() string { return path.Join(s.Folders.Home, SecretsName) }

// ToolsFile is the daemon's note of the tooling it runs.
func (s Settings) ToolsFile() string { return path.Join(s.Folders.Daemon, ToolsName) }

// DaemonFile is the landing daemon's file.
func (s Settings) DaemonFile() string {
	return path.Join("/etc/landing/daemons", s.Daemon.Name+".toml")
}

// CredsDir is the daemon user's credentials folder on the box.
func (s Settings) CredsDir() string { return path.Join(s.Folders.Config, s.PC.Folder) }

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
