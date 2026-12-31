// Package broker reads the monitor's login to the pod pool's broker from the broker login folder the computer's settings name: the
// login in monitor.json (or its key beside it) and the broker's address in the pool's own settings beside it (pod-pool.toml, [broker] url). The login stays
// where `pod-pool` keeps it; it is never copied. The password is never part of an error.
package broker

import (
	"errors"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
)

// PoolFile is the pool's settings file in a login folder.
const PoolFile = "pod-pool.toml"

// Login is where the pool's broker is and the login that may call pods.list and nothing else.
type Login struct {
	URL  string
	Sign brokerlogin.Login
}

// ErrNoLogin is a broker login this computer does not have: the credentials file or the pool's settings are missing or unusable.
var ErrNoLogin = errors.New("no broker login in the login folder")

// Read reads the monitor's login and the broker's address from folder.
func Read(folder string) (Login, error) {
	creds, err := brokerlogin.Load(filepath.Join(folder, brokerconf.MonitorCred))
	if err != nil {
		return Login{}, ErrNoLogin
	}
	var pool struct {
		Broker struct {
			URL string `toml:"url"`
		} `toml:"broker"`
	}
	// Not strict: the file is the pool's, and its other tables are not this reader's.
	if _, err := toml.DecodeFile(filepath.Join(folder, PoolFile), &pool); err != nil || pool.Broker.URL == "" {
		return Login{}, ErrNoLogin
	}
	return Login{URL: pool.Broker.URL, Sign: creds}, nil
}
