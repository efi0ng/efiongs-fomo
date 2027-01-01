// Package sops runs the pinned sops program (getsops/sops), which keeps the ops repository's secrets encrypted with age
// keys. It is never a library and never installed for the system: it is downloaded to the Factory's cache and its
// sha-256 checked on every use. A value reaches it on standard input and no message of its own is shown.
package sops

import (
	"fmt"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// Releases is where sops is published.
const Releases = "https://github.com/getsops/sops/releases"

// Pin is the release, each system's sha-256 from the release's sops-<version>.checksums.txt.
var Pin = &manifest.Manifest{Suite: "v3.13.3", Tools: map[string]manifest.Tool{"sops": {Files: map[string]manifest.File{
	"windows-amd64": {Name: "sops-v3.13.3.amd64.exe", SHA256: "a4a9a398858fe8b2ef72d9686d930bf7c5cece9be74ad83ac3b53cfdd70e6b1c"},
	"linux-amd64":   {Name: "sops-v3.13.3.linux.amd64", SHA256: "e5bec3346a873ae91d871550f3e698c1aad962aff462a080e40f25fde17fef6b"},
	"darwin-arm64":  {Name: "sops-v3.13.3.darwin.arm64", SHA256: "b97c0d434aab577dc40310e8d22ff9e45eef4c80638ab978daae9b4681c59286"},
}}}}

// Install is the pinned program for this system in the cache of system, downloaded with fetch when it is not there.
func Install(system machinedir.System, goarch string, fetch func(url string) ([]byte, error)) (string, error) {
	key, ok := launcher.PlatformKey(system.GOOS, goarch)
	if !ok {
		return "", fmt.Errorf("sops is not pinned for %s-%s", system.GOOS, goarch)
	}
	cache, err := system.Cache("programs")
	if err != nil {
		return "", err
	}
	path, err := launcher.Source{Releases: Releases, Fetch: fetch}.Ensure(Pin, "sops", cache, key)
	if err != nil {
		return "", fmt.Errorf("the pinned sops %s is not to be had: %w", Pin.Suite, err)
	}
	return path, nil
}
