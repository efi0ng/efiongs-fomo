package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
)

// The files of a pool login folder, in the layout `pod-pool` clients keep on a machine.
const (
	LoginConfigFile = "pod-pool.toml" // [broker] url
	LoginCredsFile  = "agent.json"    // the agent login `pod-pool broker-config` wrote; a computer's agent.nk beside it stands in
	LoginSSHKeyFile = "agent_ssh_key" // the server's private key, whose public half is on every pod; a computer's computer_ssh_key beside it stands in
)

// Login is how this machine reaches the pool: the broker, its login and the key that reaches the pods.
type Login struct{ URL, CredentialsFile, SSHKeyFile string }

// Login is the pool login for a run: the config's own [pool] and ssh_key_file when no folder is given, else the
// folder's files, and then the config may hold neither. A file that is missing is named, before anything is leased.
func (c Config) Login(folder string) (Login, error) {
	own := Login{URL: c.Pool.URL, CredentialsFile: c.Pool.CredentialsFile, SSHKeyFile: c.SSHKeyFile}
	if folder == "" {
		switch {
		case own.URL == "":
			return Login{}, errors.New("pool.url and pool.credentials_file are needed, or give a login folder (--pool-login or POD_POOL_LOGIN)")
		case own.SSHKeyFile == "":
			return Login{}, errors.New("ssh_key_file is needed, or give a login folder (--pool-login or POD_POOL_LOGIN)")
		}
		return own, nil
	}
	if own != (Login{}) {
		return Login{}, errors.New("a login folder is given, so the config must leave out [pool] and ssh_key_file")
	}
	l := Login{CredentialsFile: filepath.Join(folder, LoginCredsFile), SSHKeyFile: filepath.Join(folder, LoginSSHKeyFile)}
	lacks := func(f string) (Login, error) {
		return Login{}, fmt.Errorf("the pool login folder lacks %s (%s)", f, folder)
	}
	if _, err := os.Stat(filepath.Join(folder, LoginConfigFile)); err != nil {
		return lacks(LoginConfigFile)
	}
	// A computer's own keys lie beside these names and stand in for the files.
	if !brokerlogin.Present(l.CredentialsFile) {
		return lacks(LoginCredsFile)
	}
	if _, err := computers.PodKey(l.SSHKeyFile); err != nil {
		return lacks(LoginSSHKeyFile)
	}
	var file struct {
		Broker struct {
			URL string `toml:"url"`
		} `toml:"broker"`
	}
	if _, err := toml.DecodeFile(filepath.Join(folder, LoginConfigFile), &file); err != nil {
		return Login{}, fmt.Errorf("%s: %w", filepath.Join(folder, LoginConfigFile), err)
	}
	if l.URL = file.Broker.URL; l.URL == "" {
		return Login{}, fmt.Errorf("%s has no [broker] url", filepath.Join(folder, LoginConfigFile))
	}
	return l, nil
}

// ModelLogin is optional: with it the model comes from the owner's ChatGPT subscription, asked for over the broker on the
// service named here (`internal/modellogin`), and the paid key named by model_key_env is only the fallback the owner's
// paid-key switch allows. Without it the key route is used as it always was. An older `review` refuses the table.
type ModelLogin struct {
	Subject string `toml:"subject"` // the broker subject of the login service; the only one the broker exports is modellogin.Subject
}

// Set is whether the config asks for the subscription.
func (m ModelLogin) Set() bool { return m != ModelLogin{} }

func (m ModelLogin) validate() error {
	if m.Set() && m.Subject != modellogin.Subject {
		return fmt.Errorf("model_login.subject must be %s, the subject the broker exports", modellogin.Subject)
	}
	return nil
}
