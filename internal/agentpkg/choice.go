package agentpkg

import (
	"fmt"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
)

// Highest is the highest release of repo that a Factory host's choice allows: the version or range of its own host file,
// else the Factory's range on main of repo. It lists the tags and reads the range file (one small request each) and
// places nothing.
func Highest(repo string, hostFiles []string) (string, error) {
	host, _, _, err := agentconf.ReadHost(hostFiles)
	if err != nil {
		return "", fmt.Errorf("host file: %w", err)
	}
	rng := host.Package
	if rng == "" {
		if rng, err = FactoryRange(repo); err != nil {
			return "", err
		}
	}
	req, err := agentconf.ParseRequirement(rng)
	if err != nil {
		return "", err
	}
	tag, _, err := Resolve(repo, req)
	if err != nil {
		return "", fmt.Errorf("the host's range %s: %w", rng, err)
	}
	return tag, nil
}
