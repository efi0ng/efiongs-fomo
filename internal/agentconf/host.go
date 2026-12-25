package agentconf

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// FactoryRangeFile is the file on the package repository's main that holds the Factory's range.
const FactoryRangeFile = "factory-range.toml"

// Host is what a Factory host's file says. Package is the host's own version or range (the syntax of [agents] package),
// or empty: the host then takes the Factory's range.
type Host struct {
	Package string `toml:"package"`
}

// ParseHost reads the text of a host file; an unknown key or a package the resolver cannot read is an error.
func ParseHost(text string) (Host, error) {
	var h Host
	meta, err := toml.Decode(text, &h)
	if err != nil {
		return Host{}, err
	}
	if u := meta.Undecoded(); len(u) > 0 {
		return Host{}, fmt.Errorf("unknown key %q", u[0].String())
	}
	h.Package = strings.TrimSpace(h.Package) // a blank package is no choice of the host's own
	if _, err := ParseRequirement(h.Package); err != nil {
		return Host{}, fmt.Errorf("package %w", err)
	}
	return h, nil
}

// ReadHost reads the first of paths that exists: the user's file wins over the machine-wide one, which is read only
// when the user's is absent. found is false when none exists. A file that exists but cannot be read is an error naming it.
func ReadHost(paths []string) (h Host, path string, found bool, err error) {
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Host{}, p, false, err
		}
		h, err := ParseHost(string(data))
		if err != nil {
			return Host{}, p, false, fmt.Errorf("%s: %w", p, err)
		}
		return h, p, true, nil
	}
	return Host{}, "", false, nil
}

// Text is the host file's text: the one format every writer of the file uses (`fomo-agents host set`, and the Factory's
// set-ups that write it where `fomo-agents` is not yet placed).
func (h Host) Text() (string, error) {
	if _, err := ParseRequirement(h.Package); err != nil {
		return "", fmt.Errorf("host file package %w", err)
	}
	text := "# Marks a Factory host: fomo-agents takes the package release from the Factory's range, whatever a project's\n# [agents] package says. A package line below holds this host to a version or range of its own.\n"
	if p := strings.TrimSpace(h.Package); p != "" {
		text += fmt.Sprintf("package = %q\n", p)
	}
	return text, nil
}

// WriteHost writes the host file at path, whole or not at all: a value the resolver cannot read is refused first.
func WriteHost(path string, h Host) error {
	text, err := h.Text()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".host-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil { // a machine-wide file is read by every user
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ParseFactoryRange reads the Factory's range file: one package value, read by the same resolver as every other.
func ParseFactoryRange(text string) (string, error) {
	var h Host
	meta, err := toml.Decode(text, &h)
	if err != nil {
		return "", fmt.Errorf("%s: package %w", FactoryRangeFile, err)
	}
	if u := meta.Undecoded(); len(u) > 0 {
		return "", fmt.Errorf("%s: unknown key %q", FactoryRangeFile, u[0].String())
	}
	if strings.TrimSpace(h.Package) == "" {
		return "", fmt.Errorf("%s: no package line", FactoryRangeFile)
	}
	if _, err := ParseRequirement(h.Package); err != nil {
		return "", fmt.Errorf("%s: %w", FactoryRangeFile, err)
	}
	return strings.TrimSpace(h.Package), nil
}
