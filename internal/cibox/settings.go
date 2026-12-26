// Package cibox holds what every `ci-box` command needs: the project's settings file (the Droplet, its users, folders,
// services, programs, secrets and settings lists, pod prefixes, trial names and the optional parts) and the computer's
// own secrets and settings by name. Nothing here names a project: every fact is read from the files, and every path on
// the box is a Linux path on any system (package path, never filepath).
//
// The file is named by the `[ci_box]` table of the project's factory.toml. What `[landing]` holds is read from there and
// is never said twice. A central Droplet has no such file: its box file (boxfile.go) and the Factory's values
// (central.go) make the same Box.
package cibox

import "github.com/efi0ng/efiongs-fomo/internal/landing/daemon"

// Settings is the box's settings file. Every key is required unless it is tagged optional; an unknown or missing key is
// refused by name before anything is created. A path on the box is absolute.
type Settings struct {
	Droplet  Droplet  `toml:"droplet"`
	Users    Users    `toml:"users"`
	Folders  Folders  `toml:"folders"`
	Services Services `toml:"services"`
	Programs Programs `toml:"programs"`
	Pool     Pool     `toml:"pool"`
	Daemon   Daemon   `toml:"daemon"`
	PC       PC       `toml:"pc"`
	Secrets  Secrets  `toml:"secrets"`
	Names    Names    `toml:"settings"`
	Trial    Trial    `toml:"trial"`
	// Sweeps are the daemon's schedules `status` reports, in the order it prints them.
	Sweeps []Sweep `toml:"sweep"`
	// Jobs are the kinds the job service starts, in the order its file lists them.
	Jobs []Job `toml:"job"`
	// MapCaretaker is what the audit's job needs of the project: optional, and needed exactly when a job of kind map-caretaker is listed.
	MapCaretaker *MapCaretaker `toml:"map_caretaker"`
	// Pages is the agents' pages server, an optional last part of the set-up: a project without it has none.
	Pages *Pages `toml:"pages"`
	// DevPod is what the project adds to the dev pod's settings file on this computer: optional, so a project with none writes the pool, the report and the folders only.
	DevPod *DevPod `toml:"dev_pod"`
}

// Droplet is the machine and the names that find it: the name is also its tailnet host name and its DigitalOcean tag.
type Droplet struct {
	Name  string `toml:"name"`
	Size  string `toml:"size"`
	Image string `toml:"image"`
	// SwapGB is the swap file's size.
	SwapGB int `toml:"swap_gb"`
	// Repo is where the box clones the project from (an ssh address).
	Repo string `toml:"repo"`
	// Label names the project in the units' descriptions and the sudo rule's comment.
	Label string `toml:"label"`
	// HostKey is the git host's published public key (one known_hosts line), trusted instead of the first sight of it.
	HostKey string `toml:"host_key"`
}

// Users are the box's accounts: the daemon's own, and the broker's. The scope step's user is `[landing] scope_user`.
type Users struct {
	Daemon string `toml:"daemon"`
	Broker string `toml:"broker"`
	// BrokerHome and ScopeHome are the homes of the broker's user and of the scope step's user. Sudoers is the daemon user's drop-in: optional, the Factory's own
	// name (DefaultSudoers) when the file leaves it out.
	BrokerHome string `toml:"broker_home"`
	ScopeHome  string `toml:"scope_home"`
	Sudoers    string `toml:"sudoers" optional:"true"`
}

// Folders are the box's folders.
type Folders struct {
	Home     string `toml:"home"`      // the daemon user's home and the project's folder: landing.json, the settings and secrets files
	App      string `toml:"app"`       // the clone the daemon and the jobs run from
	Work     string `toml:"work"`      // the landing clone
	JobsWork string `toml:"jobs_work"` // the test and suite jobs' own clone
	JobLogs  string `toml:"job_logs"`
	Daemon   string `toml:"daemon"` // the daemon's own: tools.json, daemon.stop
	Review   string `toml:"review"`
	Bin      string `toml:"bin"`    // the program the daemon's service runs, which its update replaces
	Config   string `toml:"config"` // the daemon user's .config, which holds its credentials folder by default
	// Credentials is the daemon user's credentials folder: optional, `<config>/<[pc] folder>` when the file leaves it out (a live box keeps the folder it has).
	Credentials string `toml:"credentials" optional:"true"`
}

// Services are the systemd services' names, without ".service".
type Services struct {
	Daemon    string `toml:"daemon"`
	Broker    string `toml:"broker"`
	Pool      string `toml:"pool"`
	Cistore   string `toml:"cistore"`
	Jobs      string `toml:"jobs"`
	NeedsYou  string `toml:"needs_you"`
	Memory    string `toml:"memory"`
	Provision string `toml:"provision"`
	// ProvisionScript is the project's own set-up script, a path in its release, which the provisioning service runs first.
	ProvisionScript string `toml:"provision_script"`
}

// Programs says where the pinned programs are put on the box; their names are the Factory's.
type Programs struct {
	Dir string `toml:"dir"`
}

// Pool is the pod pool's place on the box and the address of its broker.
type Pool struct {
	Dir        string `toml:"dir"`
	BrokerPort int    `toml:"broker_port"`
	// Template is the pool file's path in the project's release: marks in it are filled at a start.
	Template string `toml:"template"`
	// PodTag is the one tailnet tag the pod OAuth client may give a key, which the log store service mints each job's pod key with.
	PodTag string `toml:"pod_tag"`
}

// Daemon is the landing daemon's file, /etc/landing/daemons/<name>.toml, and the facts the set-up writes into it. The daemon's folders, programs and
// the project's job kinds come from the other tables; what the project itself says (target, markers, release lines) is in its factory.toml.
type Daemon struct {
	Name string `toml:"name"`
	// Repo is the project as the host lands it (owner/name).
	Repo string `toml:"repo"`
	// LogPrefix is the project's place in the log store.
	LogPrefix string `toml:"log_prefix"`
	// ClientIDSecret names the secrets-file key that holds the GitHub App's client id; the App's key file is the daemon user's github-app.pem.
	ClientIDSecret string `toml:"client_id_secret"`
	// Tools are the pinned programs besides `landing` that the daemon user's cache must hold, which the daemon's update fetches.
	Tools []string `toml:"tools"`
	// Progress is the command that makes a plan's progress-log link, run by the review job with the plan's slug as its last word.
	Progress []string `toml:"progress"`
	// DevBot and DevEmail are the session bot's login and commit email, which the review desk's settings may name as marks. Left out, `Load` takes them
	// from the project's factory.toml (`dev_bot`, `dev_bot_id`), so the bot is named once; a value given here wins.
	DevBot   string `toml:"dev_bot" optional:"true"`
	DevEmail string `toml:"dev_email" optional:"true"`
	// ReviewRepos is the project's list of the repositories whose reviews the desk answers, a path in its release.
	ReviewRepos string `toml:"review_repos"`
}

// PC is what this computer keeps of the box.
type PC struct {
	// Folder is the name of the box's credentials folder below the box's config folder when `[folders] credentials` is left out, and of this computer's older
	// CI logins folder below the user's local folder (used while it is there and the Factory's own is not). Optional: DefaultPCFolder when left out.
	Folder string `toml:"folder" optional:"true"`
	// SettingsFile is the computer's settings file below the local folder, used when no SETTINGS_FILE names one.
	SettingsFile string `toml:"settings_file"`
	// CistoreConfig is the project's log store key names, a path in the project; it is read by the program that reads the sweeps' records.
	CistoreConfig string `toml:"cistore_config"`
	// DeployKeyFile is this computer's copy of the read-only deploy key a new box is given, a path below the user's home: optional, DefaultDeployKeyFile when left out.
	DeployKeyFile string `toml:"deploy_key_file" optional:"true"`
}

// Secrets are the names of the computer's secrets, in lists the project owns.
type Secrets struct {
	Box      []string `toml:"box"`      // copied to the box's secrets file
	Required []string `toml:"required"` // a start refuses without them
	Trial    []string `toml:"trial"`    // all a trial box's secrets file holds
	// TrialRequired are the ones a trial start refuses without: the pool's providers need at least these.
	TrialRequired []string `toml:"trial_required"`
	Bucket        []string `toml:"bucket"` // the log store's keys, optional on the box
	PodOAuth      []string `toml:"pod_oauth"`
	// AppKeyFile and CaretakerKeyFile name the settings that hold a key file's path on this computer.
	AppKeyFile       string `toml:"app_key_file"`
	CaretakerKeyFile string `toml:"caretaker_key_file" optional:"true"`
}

// Names are the names of the project's settings: the ones a start copies, the ones `settings set` accepts and the ones
// a single landing may be given.
type Names struct {
	Box      []string `toml:"box"`
	Settable []string `toml:"settable"`
	Once     []string `toml:"once"`
}

// Trial is what makes a Droplet a trial one: its name, and the prefixes its pods get, so a trial never reaches the live
// box's pods. Each prefix ends in "-" and none begins another.
type Trial struct {
	NamePrefix      string `toml:"name_prefix"`
	MaxSuffix       int    `toml:"max_suffix"`
	PodPrefix       string `toml:"pod_prefix"`
	DevPrefix       string `toml:"dev_prefix"`
	LandingPrefix   string `toml:"landing_prefix"`
	LeaseMinutes    int    `toml:"lease_minutes"`
	IdleMinutes     int    `toml:"idle_minutes"`
	BackstopMinutes int    `toml:"backstop_minutes"`
}

// Sweep is one daemon schedule: the name of its records, the setting that holds its period in days, and what else decides when it is due.
type Sweep struct {
	Name    string `toml:"name"`
	Setting string `toml:"setting"`
	// Job is the [[job]] the daemon starts for it, and Task what the daemon does with the run ("suite", or "check:" and the name of the project's own check).
	Job  string `toml:"job"`
	Task string `toml:"task"`
	Note string `toml:"note" optional:"true"`
}

// Pages is the agents' pages server: Caddy on a socket over a copy of the pages repository, which `tailscale serve` shows to one reader.
type Pages struct {
	User          string `toml:"user"`
	Home          string `toml:"home"`
	Root          string `toml:"root"`
	ConfigDir     string `toml:"config_dir"`
	SocketDir     string `toml:"socket_dir"`
	Service       string `toml:"service"`
	PullService   string `toml:"pull_service"`
	ReaderSetting string `toml:"reader_setting"`
	// RepositorySetting names the key of the box's settings file that holds the pages repository when the release's pages file has none: the box has no owner machine folder to look it up in.
	RepositorySetting string `toml:"repository_setting" optional:"true"`
	KeyFileSecret     string `toml:"key_file_secret"`
	// ToolsDir is root's folder, readable by the pages user, where the pinned Caddy is kept.
	ToolsDir string `toml:"tools_dir"`
}

// Job kinds: what the job service runs for each, all the Factory's own commands.
const (
	JobTest         = "test"            // `landing test`
	JobSuite        = "suite"           // `landing suite`
	JobReview       = "review"          // `review answer`
	JobDownloads    = "downloads-check" // `landing scheduled-check downloads`
	JobMapCaretaker = "map-caretaker"   // `map-caretaker run`
	// JobCheck starts the kind of a product box's own scheduled check, `landing scheduled-check NAME`: no settings file may name it.
	JobCheck = daemon.TaskCheck
)

// Job is one kind the job service starts: its name, which Factory command it runs, and its time limit.
type Job struct {
	Name             string `toml:"name"`
	Kind             string `toml:"kind"`
	TimeLimitSeconds int    `toml:"time_limit_seconds"`
}

// DevPod is the project's part of the machine file the Factory's `dev-pod` reads on this computer. Every path is below this user's local folder; the file holds names
// of files and keys, never a value.
type DevPod struct {
	// Files name the local files a pod's secret files read (keys of the machine file's [files]); the GitHub App's key file, named by the computer's own setting, is also there as app_key.
	Files map[string]string `toml:"files" optional:"true"`
	// AppKeyFrom and AppKeySetting say whose GitHub App key file dev pods get: the file of Files with that name (the dev bot's own secrets) holds a setting with
	// that name, whose value is the key file's path. Without them, the computer's own App key file (the landing bot's) is named.
	AppKeyFrom    string `toml:"app_key_from" optional:"true"`
	AppKeySetting string `toml:"app_key_setting" optional:"true"`
	// PaidKey is the name of the paid model key in the file of Files named by PaidKeyFile.
	PaidKey     string `toml:"paid_key" optional:"true"`
	PaidKeyFile string `toml:"paid_key_file" optional:"true"`
	// Model is the OpenAI model the one tiny check question goes to before a pod is rented; ClaudeTokenFile and ClaudeTokenField say where Claude's token is.
	// A model without a file is the Factory's own login file, DefaultClaudeTokenFile in the base's logins folder.
	Model            string `toml:"model" optional:"true"`
	ClaudeTokenFile  string `toml:"claude_token_file" optional:"true"`
	ClaudeTokenField string `toml:"claude_token_field" optional:"true"`
	// ExtraFile is a file of the project's own tables ([[targets]] and the like) that the project's tooling keeps up to date; its text is added to the machine file
	// when the file is there. It holds tables only: no key of the machine file's own.
	ExtraFile string `toml:"extra_file" optional:"true"`
}

// MapCaretaker is the project's part of the map caretaker job: where its two settings files are (paths in the project, read at the target's head) and the
// names of its secrets and settings. The App's key file is the one `secrets.caretaker_key_file` names. Every name must be one the box is given:
// a secret in `secrets.box`, a setting in `settings.box`.
type MapCaretaker struct {
	// Settings is the audit's own settings file and Session the `review session` settings.
	Settings string `toml:"settings"`
	Session  string `toml:"session"`
	// ClientIDSecret holds the GitHub App's client id; ModelKeySecret the model's paid key, which a project that takes the subscription leaves out.
	ClientIDSecret string `toml:"client_id_secret"`
	ModelKeySecret string `toml:"model_key_secret" optional:"true"`
	// PodCapSetting and ModelCapSetting hold the caps in dollars, each at most the session settings' own; left out, the session settings' own are used.
	PodCapSetting   string `toml:"pod_cap_setting" optional:"true"`
	ModelCapSetting string `toml:"model_cap_setting" optional:"true"`
}
