package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
)

// Source says which files make the settings.
type Source struct {
	Project     string // the project's file; empty finds it through factory.toml's [dev_pod] config, from the working folder up
	Machine     string // the machine's file; empty is DefaultMachine, which may be missing
	IdleMinutes int    // above 0: idle_minutes for this pod
}

// DefaultMachine is where the machine's file is when --machine is not given.
func DefaultMachine() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("this user has no config folder for the machine file: %w", err)
	}
	return filepath.Join(dir, "efiongs-fomo", "dev-pod.toml"), nil
}

// machineFile is what the machine's file may hold; a key of the project's file that is not a machine fact is refused in it.
type machineFile struct {
	SSHKeyFile     string            `toml:"ssh_key_file"`
	PoolSSHKeyFile string            `toml:"pool_ssh_key_file"`
	StateDir       string            `toml:"state_dir"`
	PaidKeyFile    string            `toml:"paid_key_file"`
	PaidKeyName    string            `toml:"paid_key_name"`
	Files          map[string]string `toml:"files"`
	FeedDir        string            `toml:"feed_dir"`
	KnownHostsFile string            `toml:"known_hosts_file"`
	ModelLogin     *ModelLogin       `toml:"model_login"`
	Targets        []Target          `toml:"targets"`
	Pool           Pool              `toml:"pool"`
	Report         *struct {
		Broker                string `toml:"broker"`
		DriverCredentialsFile string `toml:"driver_credentials_file"`
	} `toml:"report"`
}

// Load reads the project's file and the machine's and merges them. A key in both is refused, an unknown key is refused,
// and the machine file may be missing only when the project's file holds every machine key itself.
func Load(s Source) (Config, error) {
	project, ref, err := locateProject(s.Project)
	if err != nil {
		return Config{}, err
	}
	var c Config
	meta, err := toml.DecodeFile(project, &c)
	if err != nil {
		return Config{}, err
	}
	if keys := meta.Undecoded(); len(keys) > 0 {
		return Config{}, fmt.Errorf("%s: unknown key %s", project, keys[0])
	}
	if err := c.mergeMachine(s.Machine, project, meta); err != nil {
		return Config{}, err
	}
	if s.IdleMinutes > 0 {
		c.IdleMinutes = s.IdleMinutes
	}
	c.ProjectConfig = ref
	if _, ok := c.Commands.Update["pi"]; ok { // a leftover of a removed harness: a line, and the run goes on
		delete(c.Commands.Update, "pi")
		c.Notes = append(c.Notes, "warning: "+project+": [commands.update.pi] is ignored (no pod runs PI); remove the table")
	}
	c.settleReport()
	if err := c.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", project, err)
	}
	return c, nil
}

// machineKeys are the keys the project's file must hold when there is no machine file.
var machineKeys = [][]string{{"ssh_key_file"}, {"pool_ssh_key_file"}, {"pool", "url"}, {"pool", "credentials_file"}, {"pool", "monitor_credentials_file"}}

func (c *Config) mergeMachine(file, project string, projectMeta toml.MetaData) error {
	explicit := file != ""
	if !explicit {
		var err error
		if file, err = DefaultMachine(); err != nil {
			return err
		}
	}
	if !explicit && holdsMachineKeys(projectMeta) {
		// Today's form: the project file is the whole answer, and a machine file made since must not break it.
		if _, err := os.Stat(file); err == nil {
			c.Notes = append(c.Notes, fmt.Sprintf("the machine file %s is skipped: %s holds the machine's keys itself (pass --machine to use it)", file, project))
		}
		return nil
	}
	var m machineFile
	meta, err := toml.DecodeFile(file, &m)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if explicit || !holdsMachineKeys(projectMeta) {
			return fmt.Errorf("the machine file %s is missing, and %s does not hold the machine's keys (ssh_key_file, pool_ssh_key_file, [pool])", file, project)
		}
		return nil
	case err != nil:
		return err
	}
	if keys := meta.Undecoded(); len(keys) > 0 {
		return fmt.Errorf("%s: unknown key %s", file, keys[0])
	}
	for _, k := range leaves(meta) {
		if projectMeta.IsDefined(k...) {
			return fmt.Errorf("%s is in both %s and %s: it belongs in one", strings.Join(k, "."), project, file)
		}
	}
	c.SSHKeyFile, c.PoolSSHKeyFile = orElse(m.SSHKeyFile, c.SSHKeyFile), orElse(m.PoolSSHKeyFile, c.PoolSSHKeyFile)
	c.StateDir, c.PaidKeyFile, c.PaidKeyName = orElse(m.StateDir, c.StateDir), orElse(m.PaidKeyFile, c.PaidKeyFile), orElse(m.PaidKeyName, c.PaidKeyName)
	if len(m.Files) > 0 { // the machine's names are added to the project's, a name in both is refused above
		files := make(map[string]string, len(c.Files)+len(m.Files))
		maps.Copy(files, c.Files)
		maps.Copy(files, m.Files)
		c.Files = files
	}
	c.FeedDir, c.KnownHostsFile = orElse(m.FeedDir, c.FeedDir), orElse(m.KnownHostsFile, c.KnownHostsFile)
	if m.ModelLogin != nil {
		c.ModelLogin = m.ModelLogin
	}
	c.Targets = m.Targets
	c.Pool = Pool{URL: orElse(m.Pool.URL, c.Pool.URL), CredentialsFile: orElse(m.Pool.CredentialsFile, c.Pool.CredentialsFile),
		MonitorCredentialsFile: orElse(m.Pool.MonitorCredentialsFile, c.Pool.MonitorCredentialsFile)}
	if m.Report != nil && c.Report != nil {
		c.Report.Broker = orElse(m.Report.Broker, c.Report.Broker)
		c.Report.DriverCredentialsFile = orElse(m.Report.DriverCredentialsFile, c.Report.DriverCredentialsFile)
	}
	return nil
}

func holdsMachineKeys(meta toml.MetaData) bool {
	for _, k := range machineKeys {
		if !meta.IsDefined(k...) {
			return false
		}
	}
	return true
}

// leaves are the keys of a decoded file that hold a value, not a table.
func leaves(meta toml.MetaData) [][]string {
	keys := meta.Keys()
	var out [][]string
	for _, k := range keys {
		table := slices.ContainsFunc(keys, func(o toml.Key) bool { return len(o) > len(k) && slices.Equal(o[:len(k)], k) })
		if !table {
			out = append(out, k)
		}
	}
	return out
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// settleReport drops what needs a report broker when this machine has none: the pod does not report, and [needs_you] and
// [progress] are skipped with one line, not refused.
func (c *Config) settleReport() {
	if c.Report != nil && c.Report.Broker == "" && c.Report.DriverCredentialsFile == "" {
		c.Report = nil
	}
	if c.Report != nil || (c.Progress == nil && c.NeedsYou == nil) {
		return
	}
	c.Progress, c.NeedsYou = nil, nil
	c.Notes = append(c.Notes, "no [report] with a broker and driver login: [needs_you] and [progress] are skipped")
}

// locateProject is the project's file: the one given, else the one factory.toml's [dev_pod] config names, a path from the
// repository root (the folder of the nearest factory.toml above the working folder).
func locateProject(given string) (path, ref string, err error) {
	if given != "" {
		return given, "", nil
	}
	factory, err := agentconf.Find("", ".")
	if err != nil {
		return "", "", fmt.Errorf("no --config, and %w", err)
	}
	var doc struct {
		DevPod *struct {
			Config string `toml:"config"`
		} `toml:"dev_pod"`
	}
	if _, err := toml.DecodeFile(factory, &doc); err != nil {
		return "", "", err
	}
	if doc.DevPod == nil || doc.DevPod.Config == "" {
		return "", "", fmt.Errorf("no --config, and %s has no [dev_pod] config", factory)
	}
	if !filepath.IsLocal(filepath.FromSlash(doc.DevPod.Config)) {
		return "", "", fmt.Errorf("%s: dev_pod.config is a path from the repository root, inside it", factory)
	}
	return filepath.Join(filepath.Dir(factory), filepath.FromSlash(doc.DevPod.Config)), doc.DevPod.Config, nil
}
