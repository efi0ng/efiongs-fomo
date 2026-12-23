// Package devpodsettings is `ci-box dev-pod-settings`: the machine file the Factory's `dev-pod` reads, written from this computer's pool login and the
// project's own part (its `[dev_pod]` table in the box's settings). The file names files and keys and holds no value: it reads the two files that hold an
// address (the pool's and the log store's settings) and, when the project names one, the dev bot's secrets file for one path (the App's key file); never a
// value.
package devpodsettings

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/envfile"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// This computer's own files in the credentials folder, named for dev pods.
const (
	CallerKey  = "dev_pod_ssh_key"
	KnownHosts = "dev_pod_known_hosts"
	// cistoreConfig is the log store's settings in the credentials folder, which name the broker the reports go to.
	cistoreConfig = "cistore.toml"
	// DenylistSetting is the global git setting that names the private word list's file; the Factory's own name.
	DenylistSetting = "aft.denylist"
	// denylistEntry is the name of the word list in the machine file's [files], and in the project's.
	denylistEntry = "denylist"
)

// Refused is a reason the file is not written, in one line (names only, never a value).
type Refused string

func (r Refused) Error() string { return string(r) }

// Computer is what the file is made from: the project's facts, which computer this is, and its values by name.
type Computer struct {
	Box   *cibox.Box
	Where cibox.Where
	Get   func(name string) string
	// Denylist is the path the global git setting DenylistSetting gives, "" when it is not set.
	Denylist func() string
}

type modelLogin struct {
	Model            string `toml:"model"`
	ClaudeTokenFile  string `toml:"claude_token_file,omitempty"`
	ClaudeTokenField string `toml:"claude_token_field,omitempty"`
}

type pool struct {
	URL                    string `toml:"url"`
	CredentialsFile        string `toml:"credentials_file"`
	MonitorCredentialsFile string `toml:"monitor_credentials_file"`
}

type report struct {
	Broker                string `toml:"broker"`
	DriverCredentialsFile string `toml:"driver_credentials_file"`
}

// machine is the file's own keys: those of `internal/devpod/config`'s machine file.
type machine struct {
	SSHKeyFile     string            `toml:"ssh_key_file"`
	PoolSSHKeyFile string            `toml:"pool_ssh_key_file"`
	PaidKeyFile    string            `toml:"paid_key_file,omitempty"`
	PaidKeyName    string            `toml:"paid_key_name,omitempty"`
	FeedDir        string            `toml:"feed_dir"`
	KnownHostsFile string            `toml:"known_hosts_file"`
	ModelLogin     *modelLogin       `toml:"model_login,omitempty"`
	Pool           pool              `toml:"pool"`
	Report         *report           `toml:"report,omitempty"`
	Files          map[string]string `toml:"files,omitempty"`
}

// Text is the machine file for the pool login in this computer's credentials folder for the live box: a refusal when the login is incomplete or the pool's
// address is not in its settings. The project's extra text is added after the file's own, when its file is there.
func (c Computer) Text() (string, error) {
	box := c.Box
	folder := box.Credentials(c.Where)
	var missing []string
	for _, name := range []string{brokerconf.AgentCred, brokerconf.MonitorCred, cibox.AgentKeyName, cibox.PoolConfigName} {
		if info, err := os.Stat(filepath.Join(folder, name)); err != nil || !info.Mode().IsRegular() {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return "", Refused(fmt.Sprintf("no pod pool login in %s (%s): start the box first (ci-box start)", folder, strings.Join(missing, ", ")))
	}
	at := func(name string) string { return filepath.ToSlash(filepath.Join(folder, name)) }
	url, err := brokerURL(filepath.Join(folder, cibox.PoolConfigName), cibox.PoolConfigName)
	if err != nil {
		return "", err
	}
	m := machine{
		SSHKeyFile: at(CallerKey), PoolSSHKeyFile: at(cibox.AgentKeyName), FeedDir: filepath.ToSlash(folder), KnownHostsFile: at(KnownHosts),
		Pool: pool{URL: url, CredentialsFile: at(brokerconf.AgentCred), MonitorCredentialsFile: at(brokerconf.MonitorCred)},
	}
	if driver, store := filepath.Join(folder, brokerconf.DriverCred), filepath.Join(folder, cistoreConfig); isFile(driver) && isFile(store) { // without them the pod is brought up and does not report
		broker, err := brokerURL(store, cistoreConfig)
		if err != nil {
			return "", err
		}
		m.Report = &report{Broker: broker, DriverCredentialsFile: filepath.ToSlash(driver)}
	}
	if p := box.DevPod; p != nil {
		if err := c.addProject(&m, p); err != nil {
			return "", err
		}
	}
	if list := c.denylist(); list != "" { // after the project's names, so it moves the word list only
		if m.Files == nil {
			m.Files = map[string]string{}
		}
		m.Files[denylistEntry] = filepath.ToSlash(list)
	}
	var out bytes.Buffer
	if err := toml.NewEncoder(&out).Encode(m); err != nil {
		return "", err
	}
	text := out.String()
	if box.DevPod != nil && box.DevPod.ExtraFile != "" {
		extra, err := c.extra(text)
		if err != nil {
			return "", err
		}
		text += extra
	}
	return text, nil
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// addProject gives the machine file the project's names for this computer's files, the paid key and the model login.
func (c Computer) addProject(m *machine, p *cibox.DevPod) error {
	local := cibox.LocalFolder(c.Where)
	if local == "" {
		return Refused("this machine has no local settings folder, so the owner's secrets and settings files cannot be named")
	}
	below := func(rel string) string { return filepath.ToSlash(filepath.Join(local, filepath.FromSlash(rel))) }
	if len(p.Files) > 0 {
		m.Files = map[string]string{}
		for name, rel := range p.Files {
			m.Files[name] = below(rel)
		}
	}
	if m.Files != nil {
		if key := c.appKeyPath(p, m.Files); key != "" { // a path, not the key
			m.Files[cibox.AppKeyEntry] = filepath.ToSlash(key)
		}
	}
	if p.PaidKey != "" {
		m.PaidKeyFile, m.PaidKeyName = m.Files[p.PaidKeyFile], p.PaidKey
	}
	if p.Model != "" {
		m.ModelLogin = &modelLogin{Model: p.Model, ClaudeTokenField: p.ClaudeTokenField}
		switch {
		case p.ClaudeTokenFile != "":
			m.ModelLogin.ClaudeTokenFile = below(p.ClaudeTokenFile)
		default: // the Factory's own login, which the Monitor writes: nothing of the project's names it
			logins, err := c.Where.System().Logins()
			if err != nil {
				return Refused("this machine has no folder for the Factory's logins, so the Claude token's file cannot be named")
			}
			m.ModelLogin.ClaudeTokenFile = filepath.ToSlash(filepath.Join(logins, cibox.DefaultClaudeTokenFile))
		}
	}
	return nil
}

// appKeyPath is the App key file dev pods get. With the project's `app_key_from` it is the path the dev bot's own secrets file names, and a file or setting that
// cannot be read gives "" (the App key is left out), never the computer's own key file, which is the landing bot's. Without it, the computer's own.
func (c Computer) appKeyPath(p *cibox.DevPod, files map[string]string) string {
	if p.AppKeyFrom == "" {
		return c.Get(c.Box.Secrets.AppKeyFile)
	}
	file := files[p.AppKeyFrom]
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	pairs, err := envfile.Parse(cibox.LF(string(data)), path.Base(file))
	if err != nil {
		return ""
	}
	for _, pair := range pairs {
		if pair.Key == p.AppKeySetting {
			return pair.Value
		}
	}
	return ""
}

// denylist is the private word list's file: the one the global git setting names, else the project's own entry in its files (which stays as it is).
func (c Computer) denylist() string {
	if c.Denylist == nil {
		return ""
	}
	return c.Denylist()
}

// extra is the project's own text, from its file below this computer's local folder, to go after the file's own: tables only, so no key of the machine file
// can be given twice. A file that is not there adds nothing (its tooling writes it when it has something to say).
func (c Computer) extra(own string) (string, error) {
	rel := c.Box.DevPod.ExtraFile
	file := filepath.Join(cibox.LocalFolder(c.Where), filepath.FromSlash(rel))
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", Refused(fmt.Sprintf("the extra text %s cannot be read", path.Base(rel)))
	}
	text := cibox.LF(string(data))
	var tables map[string]any
	if _, err := toml.Decode(text, &tables); err != nil {
		return "", Refused(fmt.Sprintf("the extra text %s is not TOML", path.Base(rel)))
	}
	for key, v := range tables {
		switch v.(type) {
		case map[string]any, []map[string]any:
		default:
			return "", Refused(fmt.Sprintf("the extra text %s gives the key %s: it holds tables only", path.Base(rel), key))
		}
	}
	text = "\n" + strings.TrimRight(text, "\n") + "\n"
	if _, err := toml.Decode(own+text, &map[string]any{}); err != nil {
		return "", Refused(fmt.Sprintf("the extra text %s does not fit the file: a table is given twice", path.Base(rel)))
	}
	return text, nil
}

// brokerURL is the broker's address in a settings file's [broker] table.
func brokerURL(file, name string) (string, error) {
	var doc struct {
		Broker struct {
			URL string `toml:"url"`
		} `toml:"broker"`
	}
	if _, err := toml.DecodeFile(file, &doc); err != nil || doc.Broker.URL == "" {
		return "", Refused(fmt.Sprintf("%s does not name the broker ([broker] url)", name))
	}
	return doc.Broker.URL, nil
}

// Write writes the machine file at machine ("" is the Factory's own place under the user's config folder) from the pool login, whole or not at all, readable by
// its user only; its path. A refusal writes nothing.
func (c Computer) Write(machineFile string) (string, error) {
	text, err := c.Text()
	if err != nil {
		return "", err
	}
	if machineFile == "" {
		if machineFile, err = config.DefaultMachine(); err != nil {
			return "", Refused("this machine has no user config folder for the machine file")
		}
	}
	if err := os.MkdirAll(filepath.Dir(machineFile), 0o700); err != nil {
		return "", fmt.Errorf("the machine file's folder cannot be made")
	}
	if err := privatefile.Write(machineFile, []byte(text)); err != nil {
		return "", fmt.Errorf("the machine file was not written (the old one is as it was): %w", err)
	}
	return machineFile, nil
}
