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

// FactoryHighest is the highest release of repo in the Factory's range, with the range's text.
func FactoryHighest(repo string) (tag, rng string, err error) {
	if rng, err = FactoryRange(repo); err != nil {
		return "", "", err
	}
	req, err := agentconf.ParseRequirement(rng)
	if err != nil {
		return "", "", err
	}
	if tag, _, err = Resolve(repo, req); err != nil {
		return "", "", fmt.Errorf("the Factory's range %s: %w", rng, err)
	}
	return tag, rng, nil
}

// HeldNote is the one note of a host whose own package holds it below the highest release in the Factory's range (the
// words install and `landing daemon check` both say), "" when the host has no package of its own or it reaches the highest.
// placed is the release the host is at; with none, the highest its choice allows.
func HeldNote(repo string, hostFiles []string, placed string) (string, error) {
	host, path, found, err := agentconf.ReadHost(hostFiles)
	if err != nil || !found || host.Package == "" {
		return "", err
	}
	top, rng, err := FactoryHighest(repo)
	if err != nil {
		return "", err
	}
	if placed == "" {
		if placed, err = Highest(repo, hostFiles); err != nil {
			return "", err
		}
	}
	if atLeast, _ := agentconf.ParseRequirement(">=" + top); atLeast.Matches(placed) {
		return "", nil
	}
	return HeldWords(placed, path, rng, top), nil
}

// HeldWords is the note of a host held at placed by its host file, below top, the highest of the Factory's range rng.
func HeldWords(placed, path, rng, top string) string {
	return fmt.Sprintf("note: this host is held at %s by %s; the Factory's range %s allows %s", placed, path, rng, top)
}
