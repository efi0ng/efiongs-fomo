package local

import (
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
)

// FromCI gives [broker] the address and the login of the Factory's ci folder, which `ci-box computer set-up` keeps up to
// date: the address its pool settings name, and the owner's login or this computer's key for it. Both together, and only
// where the computer's file sets neither: a default login never goes to an address somebody set, nor theirs to another.
func (c *Config) FromCI(folder string) {
	if c.Broker.URL != "" || c.Broker.CredentialsFile != "" {
		return
	}
	var pool struct {
		Broker struct {
			URL string `toml:"url"`
		} `toml:"broker"`
	}
	owner := filepath.Join(folder, brokerconf.OwnerCred)
	if _, err := toml.DecodeFile(filepath.Join(folder, "pod-pool.toml"), &pool); err != nil || pool.Broker.URL == "" || !brokerlogin.Present(owner) {
		return
	}
	c.Broker.URL, c.Broker.CredentialsFile = pool.Broker.URL, owner
}
