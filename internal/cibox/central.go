package cibox

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// The Factory's own values of a central Droplet: a box file names none of them (ParseBoxFile refuses each by name).
const (
	defaultSize   = "s-1vcpu-1gb"
	defaultImage  = "ubuntu-24-04-x64"
	defaultSwapGB = 2
	centralHome   = "/srv/factory"
	// CentralAppDir is the Factory's own release on the box: no product's clone.
	CentralAppDir = centralHome + "/app"
	// githubHostKey is GitHub's published ed25519 host key.
	githubHostKey = "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	// CentralProgressFile is what the review desk's `progress link` reads in place of a project's factory.toml, and
	// CentralProgressToml its text: the log store's settings file beside it, and the folder the logs are under.
	CentralProgressFile = "/etc/pod-pool/progress.toml"
	CentralProgressToml = "# Written by ci-box for the review desk's `progress link`. Edit nothing.\n[progress]\nwrite = \"cistore.toml\"\nfolder = \"ci-logs\"\n"
	// CentralFactoryToml is the factory.toml of the Factory's folder on the box, which `fomo-agents install` needs: it chooses nothing.
	CentralFactoryToml = "# Written by ci-box: the Factory's own folder on a Factory box, where `fomo-agents install` places the Factory's release. Edit nothing.\n"
)

var centralTrial = Trial{
	NamePrefix: "factory-trial-", MaxSuffix: 12, PodPrefix: "factory-trialpods-", DevPrefix: "factory-trialdev-", LandingPrefix: "factory-trialci-",
	LeaseMinutes: 15, IdleMinutes: 2, BackstopMinutes: 3,
}

// The names of the log store's keys, as the Factory's own cistore.toml has them.
var centralStoreKeys = [][2]string{
	{"endpoint", "CI_STORE_ENDPOINT"}, {"bucket", "CI_STORE_BUCKET"}, {"key_id", "CI_STORE_WRITE_KEY_ID"}, {"secret", "CI_STORE_WRITE_SECRET"},
}

// CentralBox is the box of a box file's text, which source names in a refusal; root is the folder whose pin names the
// Factory's programs.
func CentralBox(text, source, root string) (*Box, error) {
	f, err := ParseBoxFile(text, source)
	if err != nil {
		return nil, err
	}
	var bucket []string
	for _, k := range centralStoreKeys {
		bucket = append(bucket, k[1])
	}
	s := Settings{
		Droplet: Droplet{Name: f.Droplet.Name, Size: f.Droplet.Size, Image: f.Droplet.Image, SwapGB: f.Droplet.SwapGB, Label: "Factory", HostKey: githubHostKey},
		Users:   Users{Daemon: "factory", Broker: "nats", BrokerHome: "/var/lib/nats", Sudoers: DefaultSudoers},
		Folders: Folders{
			Home: centralHome, App: CentralAppDir, Work: centralHome + "/work", JobsWork: centralHome + "/jobs-work", JobLogs: centralHome + "/job-logs",
			Daemon: centralHome + "/daemon", Review: centralHome + "/review", Bin: centralHome + "/bin", Config: centralHome + "/.config",
		},
		Services: Services{
			Daemon: "factory-daemon", Broker: "factory-nats", Pool: "factory-pool", Cistore: "factory-cistore", Jobs: "factory-jobs",
			NeedsYou: "factory-needs-you", Memory: "factory-memory", Provision: "factory-provision",
		},
		Programs: Programs{Dir: "/usr/local/bin"},
		Pool:     Pool{Dir: "/etc/pod-pool", BrokerPort: 4222, PodTag: f.Droplet.PodTag},
		Daemon: Daemon{
			Name: "factory", LogPrefix: ".", ClientIDSecret: f.App.ClientIDSecret, Tools: []string{"cistore", "job-runner", "review"},
			Progress: []string{path.Join(CentralAppDir, ".fomo-bin", "fomo"), "progress", "link",
				"--config", CentralProgressFile, "--secrets-file", path.Join(centralHome, SecretsName)},
		},
		PC: PC{Folder: DefaultPCFolder},
		Secrets: Secrets{
			Box: f.Secrets.Box, Required: f.Secrets.Required, Trial: f.Secrets.Trial, TrialRequired: f.Secrets.TrialRequired,
			Bucket: bucket, PodOAuth: f.Secrets.PodOAuth, AppKeyFile: f.App.KeyFileSecret,
		},
		Names: Names{Box: f.Names.Box, Settable: f.Names.Settable},
		Trial: centralTrial,
		// The jobs that run a product's code are its product box's: here are only those that run the Factory's. No sweep
		// is listed: the daemon takes each product's schedules from the box file and the product's own copy.
		Jobs: []Job{{Name: "review", Kind: JobReview, TimeLimitSeconds: 3600}},
		Pages: &Pages{
			User: "pages", Home: "/var/lib/pages", Root: "/srv/pages", ConfigDir: "/etc/factory-pages", SocketDir: "/run/factory-pages",
			Service: "factory-pages", PullService: "factory-pages-pull", ReaderSetting: "PAGES_READER", RepositorySetting: "PAGES_REPOSITORY",
			KeyFileSecret: "PAGES_KEY_FILE", ToolsDir: "/usr/local/lib/factory-tools",
		},
		DevPod: f.DevPod,
	}
	for _, p := range f.Products {
		if p.Caretaker != nil {
			s.Jobs = append(s.Jobs, Job{Name: CaretakerKind(p), Kind: JobMapCaretaker, TimeLimitSeconds: caretakerLimitSeconds})
		}
	}
	b := &Box{Settings: s, Root: root, Central: f}
	// The first product's key is also what the daemon's user takes to a repository that names none of its own.
	first := b.RepoKey(f.Products[0])
	b.PC.DeployKeyFile = first.File
	b.Landing = landing.Settings{
		DeployKey: first.Key, DeployKeyProof: first.Proof,
		BotLogin: f.App.BotLogin, BotName: f.App.BotLogin, BotEmail: fmt.Sprintf("%d+%s@users.noreply.github.com", f.App.BotID, f.App.BotLogin),
	}
	return b, nil
}

// PoolTemplate is the pool settings with their marks still in them: a central Droplet's are the Factory's with its box
// file's pods, a product's box reads its release's file.
func (b *Box) PoolTemplate() (string, error) {
	if b.Central != nil {
		return poolText(centralPoolConfig(b.Central))
	}
	data, err := os.ReadFile(filepath.Join(b.Root, filepath.FromSlash(b.Pool.Template)))
	return string(data), err
}

// StoreKeys is the log store's [keys] table: names, never a value.
func (b *Box) StoreKeys() (string, error) {
	if b.Central != nil {
		var text strings.Builder
		text.WriteString("[keys]\n")
		for _, k := range centralStoreKeys {
			fmt.Fprintf(&text, "%s = %q\n", k[0], k[1])
		}
		return text.String(), nil
	}
	data, err := os.ReadFile(b.CistoreConfigPath())
	return string(data), err
}

// CistoreConfigFile is the log store's settings file the pinned cistore reads on this computer: a product's own, else the
// one a central Droplet's start wrote beside the logins.
func (b *Box) CistoreConfigFile(credentials string) string {
	if b.Central != nil {
		return filepath.Join(credentials, "cistore.toml")
	}
	return b.CistoreConfigPath()
}
