// Package pins is the one file of versions and checksums of what an account's set-up installs (Node, Claude Code, OpenCode, rg,
// fd, jq and gitleaks, with the sha256 of each download for windows-amd64 and linux-amd64) and of what the Factory's pod image
// holds, which adds the image-only tools (Go, cistore, needs-you; linux-amd64). A raise is a change to pins.toml.
package pins

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

//go:embed pins.toml
var file string

// The platforms the pins hold; the release names of dev-pod's platforms.
const (
	LinuxAMD64   = "linux-amd64"
	WindowsAMD64 = "windows-amd64"
)

// Download is one archive (or one program) and the sha256 its publisher lists for it.
type Download struct {
	URL    string `toml:"url"`
	SHA256 string `toml:"sha256"`
}

// Tool is one pinned tool. Exactly one of Into (a runtime unpacked whole), Npm (a package installed from npm) and Program (a
// program taken from the download into tools/bin) is set. Image marks one only the pod image installs: it needs a download for
// linux-amd64 alone.
type Tool struct {
	Name    string   `toml:"name"`
	Version string   `toml:"version"`
	Into    string   `toml:"into"`
	Npm     string   `toml:"npm"`
	Program string   `toml:"program"`
	Image   bool     `toml:"image"`
	Linux   Download `toml:"linux-amd64"`
	Windows Download `toml:"windows-amd64"`
}

// Download is the tool's download for the platform, its url with the version in place; ok is false for npm packages.
func (t Tool) Download(platform string) (d Download, ok bool) {
	if t.Npm != "" {
		return Download{}, false
	}
	d = t.Linux
	if platform == WindowsAMD64 {
		d = t.Windows
	}
	d.URL = strings.ReplaceAll(d.URL, "{version}", t.Version)
	return d, true
}

var sum = regexp.MustCompile(`^[0-9a-f]{64}$`)

// All is what an account's set-up installs, in install order, read from the embedded file.
func All() ([]Tool, error) {
	tools, err := Parse(file)
	return slices.DeleteFunc(tools, func(t Tool) bool { return t.Image }), err
}

// Image is every tool of the embedded file, the image-only ones too: what the pod image is built from.
func Image() ([]Tool, error) { return Parse(file) }

// Parse reads a pin file and refuses a tool that is not exactly one of the three kinds, a download without a url or a
// publisher's sum, and a name given twice.
func Parse(text string) ([]Tool, error) {
	var f struct {
		Tool []Tool `toml:"tool"`
	}
	meta, err := toml.Decode(text, &f)
	if err != nil {
		return nil, fmt.Errorf("the pin file: %w", err)
	}
	if keys := meta.Undecoded(); len(keys) > 0 {
		return nil, fmt.Errorf("the pin file: unknown key %s", keys[0])
	}
	seen := map[string]bool{}
	for _, t := range f.Tool {
		kinds := 0
		for _, s := range []string{t.Into, t.Npm, t.Program} {
			if s != "" {
				kinds++
			}
		}
		if t.Name == "" || t.Version == "" || kinds != 1 || seen[t.Name] {
			return nil, fmt.Errorf("the pin file: the tool %q needs a unique name, a version and one of into, npm and program", t.Name)
		}
		seen[t.Name] = true
		platforms := []string{LinuxAMD64, WindowsAMD64}
		if t.Image {
			platforms = platforms[:1]
		}
		for _, p := range platforms {
			if d, ok := t.Download(p); ok && (d.URL == "" || !sum.MatchString(d.SHA256)) {
				return nil, fmt.Errorf("the pin file: %s needs a url and a sha256 (64 hex digits) for %s", t.Name, p)
			}
		}
	}
	return f.Tool, nil
}
