package local

import (
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
)

// FromCI fills what the computer's file leaves out of [broker] from the Factory's ci folder, which `ci-box computer
// set-up` keeps up to date: the address its pool settings name, and the owner's login or this computer's key for it.
// What the folder does not have stays empty.
func (c *Config) FromCI(folder string) {
	if c.Broker.URL == "" {
		var pool struct {
			Broker struct {
				URL string `toml:"url"`
			} `toml:"broker"`
		}
		if _, err := toml.DecodeFile(filepath.Join(folder, "pod-pool.toml"), &pool); err == nil {
			c.Broker.URL = pool.Broker.URL
		}
	}
	if owner := filepath.Join(folder, brokerconf.OwnerCred); c.Broker.CredentialsFile == "" && brokerlogin.Present(owner) {
		c.Broker.CredentialsFile = owner
	}
}
