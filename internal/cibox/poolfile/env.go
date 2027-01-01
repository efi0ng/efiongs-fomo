package poolfile

import (
	"fmt"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/envfile"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// ProviderKeys are the names of the settings that hold the pool providers' keys, in the order the pool file lists them.
func ProviderKeys(text string) ([]string, error) {
	filled, err := Fill(text, []string{"TAILNET_IP", "TAILNET_NAME", "CREDENTIALS_FILE", "AGENT_PUBLIC_KEY"}, map[string]string{"TAILNET_IP": "0.0.0.0", "TAILNET_NAME": "x", "CREDENTIALS_FILE": "x", "AGENT_PUBLIC_KEY": "x"})
	if err != nil {
		return nil, err
	}
	var c pool.Config
	if _, err := toml.Decode(filled, &c); err != nil {
		return nil, fmt.Errorf("the pool settings cannot be read: %w", err)
	}
	var keys []string
	if c.Rental != nil {
		for _, e := range c.Rental.Providers {
			keys = append(keys, e.KeyEnv)
		}
	}
	return keys, nil
}

// Env is what the pool service reads from its own file: the providers' keys the pool settings name that this computer has, and nothing else. A start writes
// it and a secrets push keeps it level.
func Env(box *cibox.Box, get func(name string) string, text string) (string, error) {
	names, err := ProviderKeys(text)
	if err != nil {
		return "", err
	}
	return envfile.Dump(box.SecretPairs(get, names, false))
}
