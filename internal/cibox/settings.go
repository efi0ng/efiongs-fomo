// Package cibox holds what every `ci-box` command needs: the box it works on (its Droplet, users, folders, services,
// programs, secrets and settings lists, pod prefixes, trial names and the optional parts) and this computer's own
// secrets and settings by name. Nothing here names a project: a central Droplet is its box file (boxfile.go) and the
// Factory's values (central.go), a product box its product's two files and the Factory's values (productbox.go). Every
// path on a box is a Linux path on any system (package path, never filepath).
package cibox

import (
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// Box is a box's facts: a central Droplet's or a product box's.
type Box struct {
	Settings
	Landing landing.Settings
	// Root is the box file's folder (on a Droplet, the release's), whose pin names the Factory's programs and whose .env
	// names this computer's files.
	Root string
	// Central is the box file of a central Droplet; nil for a product box.
	Central *BoxFile
	// Product is what a product box has besides its settings; nil for a central Droplet.
	Product *ProductBox
}

// Settings are what a box is built from. A path on the box is absolute.
type Settings struct {
	Droplet  Droplet
	Users    Users
	Folders  Folders
	Services Services
	Programs Programs
	Pool     Pool
	Daemon   Daemon
	PC       PC
	Secrets  Secrets
	Names    Names
	Trial    Trial
	// Jobs are the kinds the job service starts, in the order its file lists them.
	Jobs []Job
	// Pages is the agents' pages server, an optional last part of the set-up: a product box has none.
	Pages *Pages
	// DevPod is what the box file adds to the dev pod's settings file on this computer: optional, so a box file with none writes the pool, the report and the folders only.
	DevPod *DevPod
}

// Droplet is the machine and the names that find it: the name is also its tailnet host name and its DigitalOcean tag.
type Droplet struct {
	Name  string
	Size  string
	Image string
	// SwapGB is the swap file's size.
	SwapGB int
	// Repo is where a product box clones its product from (an ssh address).
	Repo string
	// Label names the box in the units' descriptions and the sudo rule's comment.
	Label string
	// HostKey is the git host's published public key (one known_hosts line), trusted instead of the first sight of it.
	HostKey string
}

// Users are the box's accounts: the daemon's own, and the broker's. The scope step's user is `[landing] scope_user`.
type Users struct {
	Daemon string
	Broker string
	// BrokerHome and ScopeHome are the homes of the broker's user and of the scope step's user. Sudoers is the daemon user's drop-in.
	BrokerHome string
	ScopeHome  string
	Sudoers    string
}

// Folders are the box's folders.
type Folders struct {
	Home     string // the daemon user's home: the settings and secrets files
	App      string // the Factory's release, which the daemon and its jobs run from
	Work     string // the landing clone
	JobsWork string // the test and suite jobs' own clone
	JobLogs  string
	Daemon   string // the daemon's own: tools.json, daemon.stop
	Review   string
	Bin      string // the program the daemon's service runs, which its update replaces
	Config   string // the daemon user's .config, which holds its credentials folder
}

// Services are the systemd services' names, without ".service".
type Services struct {
	Daemon    string
	Broker    string
	Pool      string
	Cistore   string
	Jobs      string
	NeedsYou  string
	Memory    string
	Provision string
	// ProvisionScript is a product's own set-up script, a path in its repository, which its box's provisioning service runs first.
	ProvisionScript string
}

// Programs says where the pinned programs are put on the box; their names are the Factory's.
type Programs struct {
	Dir string
}

// Pool is the pod pool's place on the box and the address of its broker.
type Pool struct {
	Dir        string
	BrokerPort int
	// PodTag is the one tailnet tag the pod OAuth client may give a key, which the log store service mints each job's pod key with.
	PodTag string
}

// Daemon is the landing daemon's file, /etc/landing/daemons/<name>.toml, and the facts the set-up writes into it.
type Daemon struct {
	Name string
	// ClientIDSecret names the secrets-file key that holds the GitHub App's client id; the App's key file is the daemon user's github-app.pem.
	ClientIDSecret string
	// Tools are the pinned programs besides `landing` that the daemon user's cache must hold, which the daemon's update fetches.
	Tools []string
	// Progress is the command that makes a plan's progress-log link, run by the review job with the plan's slug as its last word.
	Progress []string
}

// PC is what this computer keeps of the box.
type PC struct {
	// Folder is the name of the box's credentials folder below the box's config folder, and of this computer's older CI logins folder below the user's local folder
	// (used while it is there and the Factory's own is not).
	Folder string
	// DeployKeyFile is this computer's copy of the read-only deploy key a new box is given, a path below the user's home.
	DeployKeyFile string
}

// Secrets are the names of the computer's secrets, in the box file's lists.
type Secrets struct {
	Box      []string // copied to the box's secrets file
	Required []string // a start refuses without them
	Trial    []string // all a trial box's secrets file holds
	// TrialRequired are the ones a trial start refuses without: the pool's providers need at least these.
	TrialRequired []string
	Bucket        []string // the log store's keys, optional on the box
	PodOAuth      []string
	// AppKeyFile names the setting that holds the App's key file's path on this computer.
	AppKeyFile string
}

// Names are the names of the box's settings: the ones a start copies, the ones `settings set` accepts and the ones
// a single landing may be given.
type Names struct {
	Box      []string
	Settable []string
	Once     []string
}

// Trial is what makes a Droplet a trial one: its name, and the prefixes its pods get, so a trial never reaches the live
// box's pods. Each prefix ends in "-" and none begins another.
type Trial struct {
	NamePrefix      string
	MaxSuffix       int
	PodPrefix       string
	DevPrefix       string
	LandingPrefix   string
	LeaseMinutes    int
	IdleMinutes     int
	BackstopMinutes int
}

// Pages is the agents' pages server: Caddy on a socket over a copy of the pages repository, which `tailscale serve` shows to one reader.
type Pages struct {
	User          string
	Home          string
	Root          string
	ConfigDir     string
	SocketDir     string
	Service       string
	PullService   string
	ReaderSetting string
	// RepositorySetting names the key of the box's settings file that holds the pages repository when the release's pages file has none: the box has no owner machine folder to look it up in.
	RepositorySetting string
	KeyFileSecret     string
	// ToolsDir is root's folder, readable by the pages user, where the pinned Caddy is kept.
	ToolsDir string
}

// Job kinds: what the job service runs for each, all the Factory's own commands.
const (
	JobTest         = "test"          // `landing test`
	JobSuite        = "suite"         // `landing suite`
	JobReview       = "review"        // `review answer`
	JobMapCaretaker = "map-caretaker" // `map-caretaker run`
	// JobUpdate starts a product box's self-update service and takes no argument.
	JobUpdate = "update"
	// JobCheck starts the kind of a product box's own scheduled check, `landing scheduled-check NAME`.
	JobCheck = daemon.TaskCheck
)

// Job is one kind the job service starts: its name, which Factory command it runs, and its time limit.
type Job struct {
	Name             string
	Kind             string
	TimeLimitSeconds int
}

// JobOfKind is the name of the first job of the kind: the daemon's own kind for its reviews.
func (s Settings) JobOfKind(kind string) string {
	for _, j := range s.Jobs {
		if j.Kind == kind {
			return j.Name
		}
	}
	return ""
}
